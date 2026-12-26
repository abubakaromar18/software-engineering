#pragma once

// A work-stealing thread pool.
//
//   * Each worker owns a lock-free Chase-Lev deque. Tasks submitted from inside a
//     worker go to that worker's deque (LIFO for the owner, FIFO for thieves).
//   * Tasks submitted from outside the pool go to a mutex-protected global
//     injection queue.
//   * An idle worker looks in its own deque, then the injection queue, then
//     steals from a randomly chosen victim, and only then parks on a condition
//     variable.
//   * submit() returns a std::future; post() is fire-and-forget.
//   * shutdown(Drain) finishes every accepted task; shutdown(Cancel) stops after
//     the tasks currently running and discards the rest (their futures report
//     std::future_errc::broken_promise).

#include "workpool/chase_lev_deque.hpp"
#include "workpool/errors.hpp"
#include "workpool/unique_function.hpp"

#include <atomic>
#include <chrono>
#include <condition_variable>
#include <cstddef>
#include <cstdint>
#include <deque>
#include <exception>
#include <functional>
#include <future>
#include <memory>
#include <mutex>
#include <thread>
#include <type_traits>
#include <utility>
#include <vector>

namespace workpool {

struct ThreadPoolOptions {
    // Number of worker threads; 0 means std::thread::hardware_concurrency() (at least 1).
    std::size_t threads = 0;
    // Initial capacity of each worker's deque. Must be a power of two; deques grow as needed.
    std::size_t deque_capacity = 256;
    // Called on the worker thread when a post()ed task throws. submit()ed tasks
    // never reach this: their exceptions are delivered through the future.
    std::function<void(std::exception_ptr)> on_uncaught_exception;
};

enum class ShutdownMode {
    Drain,   // run every task already accepted, including tasks those tasks spawn
    Cancel,  // finish running tasks, discard queued ones
};

struct WorkerStats {
    std::uint64_t executed = 0;  // tasks this worker ran
    std::uint64_t stolen = 0;    // of which were stolen from another worker's deque
};

struct PoolStats {
    std::vector<WorkerStats> workers;
    std::uint64_t executed_by_external_helpers = 0;  // via run_pending_task() off-pool
    std::uint64_t cancelled = 0;                     // discarded by shutdown(Cancel)
    std::uint64_t uncaught_exceptions = 0;           // thrown by post()ed tasks

    [[nodiscard]] std::uint64_t total_executed() const noexcept;
    [[nodiscard]] std::uint64_t total_stolen() const noexcept;
};

class ThreadPool {
public:
    using Task = UniqueFunction<void()>;

    explicit ThreadPool(ThreadPoolOptions options = {});

    // Equivalent to shutdown(ShutdownMode::Drain). Must not run on a worker of
    // this pool (that would mean a worker joining itself).
    ~ThreadPool();

    ThreadPool(const ThreadPool&) = delete;
    ThreadPool& operator=(const ThreadPool&) = delete;
    ThreadPool(ThreadPool&&) = delete;
    ThreadPool& operator=(ThreadPool&&) = delete;

    // Schedules f(args...) and returns a future for its result. Arguments are
    // decay-copied, like std::thread. Throws PoolStoppedError once shut down.
    template <class F, class... Args>
        requires std::is_invocable_v<std::decay_t<F>, std::decay_t<Args>...>
    auto submit(F&& f, Args&&... args)
        -> std::future<std::invoke_result_t<std::decay_t<F>, std::decay_t<Args>...>> {
        using R = std::invoke_result_t<std::decay_t<F>, std::decay_t<Args>...>;
        std::packaged_task<R()> task(
            [fn = std::forward<F>(f), ... bound = std::forward<Args>(args)]() mutable -> R {
                return std::invoke(std::move(fn), std::move(bound)...);
            });
        std::future<R> future = task.get_future();
        enqueue(std::make_unique<Task>(std::move(task)));
        return future;
    }

    // Fire-and-forget. Exceptions go to ThreadPoolOptions::on_uncaught_exception.
    template <class F>
        requires std::is_invocable_v<std::decay_t<F>&>
    void post(F&& f) {
        enqueue(std::make_unique<Task>(
            [this, fn = std::forward<F>(f)]() mutable {
                try {
                    std::invoke(fn);
                } catch (...) {
                    report_uncaught(std::current_exception());
                }
            }));
    }

    // Waits for a future produced by this pool. On a worker thread it keeps
    // running other queued tasks while it waits ("help while waiting"), so
    // recursive fork/join code cannot deadlock by blocking every worker.
    // Off-pool threads simply block.
    template <class R>
    R await(std::future<R>& future) {
        if (is_worker_thread()) {
            using namespace std::chrono_literals;
            while (future.wait_for(0s) != std::future_status::ready) {
                if (!run_pending_task()) future.wait_for(50us);
            }
        }
        return future.get();
    }

    // Runs one queued task on the calling thread if any is available.
    // Returns false when nothing could be found.
    bool run_pending_task();

    // Blocks until every accepted task has finished. Not callable from a worker.
    void wait_idle();

    // Stops the pool and joins all workers. Idempotent; concurrent callers are
    // serialized. Not callable from a worker.
    void shutdown(ShutdownMode mode = ShutdownMode::Drain);

    [[nodiscard]] std::size_t thread_count() const noexcept { return workers_.size(); }
    [[nodiscard]] bool is_worker_thread() const noexcept;
    [[nodiscard]] bool accepting() const noexcept;
    [[nodiscard]] PoolStats stats() const;

private:
    enum class State { Running, Draining, Cancelling, Stopped };

    struct Worker;
    static constexpr std::size_t kNoWorker = static_cast<std::size_t>(-1);

    void enqueue(std::unique_ptr<Task> task);
    void worker_loop(std::size_t index);
    std::unique_ptr<Task> find_task(std::size_t self);
    std::unique_ptr<Task> try_steal(std::size_t self);
    void execute(std::unique_ptr<Task> task, std::size_t self);
    void finish_one() noexcept;
    void wake_one();
    void report_uncaught(std::exception_ptr error) noexcept;
    void discard_pending() noexcept;
    void stop_and_join(State target) noexcept;
    [[nodiscard]] bool should_exit() const noexcept;
    [[nodiscard]] std::size_t current_worker_index() const noexcept;

    ThreadPoolOptions options_;
    std::vector<std::unique_ptr<Worker>> workers_;

    std::atomic<State> state_{State::Running};

    // External submissions; guarded by global_mutex_, which also serializes the
    // Running -> stopping transition so no submission can slip in after it.
    mutable std::mutex global_mutex_;
    std::deque<std::unique_ptr<Task>> global_queue_;

    // Tasks accepted but not yet finished (queued + running).
    std::atomic<std::int64_t> in_flight_{0};
    // Tasks sitting in some queue. May be transiently off by one in either
    // direction because the counter is updated just after the queue operation.
    std::atomic<std::int64_t> queued_{0};
    // Workers currently parked; lets enqueue() skip the mutex when nobody sleeps.
    std::atomic<std::int64_t> sleepers_{0};

    std::mutex park_mutex_;
    std::condition_variable work_cv_;
    std::condition_variable idle_cv_;

    std::mutex shutdown_mutex_;
    std::atomic<std::size_t> external_steal_cursor_{0};
    std::atomic<std::uint64_t> external_executed_{0};
    std::atomic<std::uint64_t> cancelled_{0};
    std::atomic<std::uint64_t> uncaught_{0};
};

}  // namespace workpool
