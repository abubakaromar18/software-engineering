#include "workpool/thread_pool.hpp"

#include <algorithm>
#include <stdexcept>
#include <system_error>

namespace workpool {

namespace {

// Identifies which pool (if any) the current thread works for, so submissions
// from inside a task can go straight to that worker's own deque.
struct WorkerContext {
    const ThreadPool* pool = nullptr;
    std::size_t index = 0;
};
thread_local WorkerContext tls_context;

// xorshift64*: tiny, fast, good enough to spread steal attempts across victims.
std::uint64_t next_random(std::uint64_t& state) noexcept {
    state ^= state >> 12;
    state ^= state << 25;
    state ^= state >> 27;
    return state * 0x2545F4914F6CDD1DULL;
}

constexpr int kStealRetries = 4;

}  // namespace

struct alignas(64) ThreadPool::Worker {
    explicit Worker(std::size_t capacity, std::uint64_t seed) : deque(capacity), rng(seed) {}

    ChaseLevDeque<Task*> deque;  // raw pointers: the deque needs trivially copyable slots
    std::atomic<std::uint64_t> executed{0};
    std::atomic<std::uint64_t> stolen{0};
    std::uint64_t rng;  // touched only by the owning thread
    std::thread thread;
};

std::uint64_t PoolStats::total_executed() const noexcept {
    std::uint64_t total = executed_by_external_helpers;
    for (const auto& w : workers) total += w.executed;
    return total;
}

std::uint64_t PoolStats::total_stolen() const noexcept {
    std::uint64_t total = 0;
    for (const auto& w : workers) total += w.stolen;
    return total;
}

ThreadPool::ThreadPool(ThreadPoolOptions options) : options_(std::move(options)) {
    std::size_t count = options_.threads;
    if (count == 0) count = std::max(1u, std::thread::hardware_concurrency());

    workers_.reserve(count);
    for (std::size_t i = 0; i < count; ++i) {
        // Seeds must be non-zero for xorshift.
        workers_.push_back(std::make_unique<Worker>(options_.deque_capacity,
                                                    0x9E3779B97F4A7C15ULL * (i + 1)));
    }

    try {
        for (std::size_t i = 0; i < count; ++i) {
            workers_[i]->thread = std::thread([this, i] { worker_loop(i); });
        }
    } catch (...) {
        // Some threads may already be running; stop them before propagating.
        stop_and_join(State::Cancelling);
        throw;
    }
}

ThreadPool::~ThreadPool() { shutdown(ShutdownMode::Drain); }

bool ThreadPool::is_worker_thread() const noexcept { return tls_context.pool == this; }

std::size_t ThreadPool::current_worker_index() const noexcept {
    return is_worker_thread() ? tls_context.index : kNoWorker;
}

bool ThreadPool::accepting() const noexcept { return state_.load() == State::Running; }

void ThreadPool::enqueue(std::unique_ptr<Task> task) {
    const std::size_t self = current_worker_index();
    if (self != kNoWorker) {
        // A running task is spawning work. During a drain this must still be
        // allowed, otherwise fork/join code could not finish.
        const State state = state_.load();
        if (state != State::Running && state != State::Draining) throw PoolStoppedError{};
        in_flight_.fetch_add(1);
        workers_[self]->deque.push(task.release());
    } else {
        std::lock_guard lock(global_mutex_);
        if (state_.load() != State::Running) throw PoolStoppedError{};
        in_flight_.fetch_add(1);
        global_queue_.push_back(std::move(task));
    }
    queued_.fetch_add(1);
    wake_one();
}

void ThreadPool::wake_one() {
    // seq_cst pairs with the worker's sleepers_ increment followed by its
    // queued_ check: either we see the sleeper, or it sees our task.
    if (sleepers_.load() > 0) {
        // Taking the mutex orders this notify after a worker that has checked
        // its predicate but not yet blocked, preventing a lost wake-up.
        { std::lock_guard lock(park_mutex_); }
        work_cv_.notify_one();
    }
}

std::unique_ptr<ThreadPool::Task> ThreadPool::find_task(std::size_t self) {
    if (self != kNoWorker) {
        if (auto local = workers_[self]->deque.pop()) {
            queued_.fetch_sub(1);
            return std::unique_ptr<Task>(*local);
        }
    }
    {
        std::lock_guard lock(global_mutex_);
        if (!global_queue_.empty()) {
            auto task = std::move(global_queue_.front());
            global_queue_.pop_front();
            queued_.fetch_sub(1);
            return task;
        }
    }
    return try_steal(self);
}

std::unique_ptr<ThreadPool::Task> ThreadPool::try_steal(std::size_t self) {
    const std::size_t n = workers_.size();
    const std::size_t start = self != kNoWorker
                                  ? static_cast<std::size_t>(next_random(workers_[self]->rng) % n)
                                  : external_steal_cursor_.fetch_add(1, std::memory_order_relaxed) % n;

    for (std::size_t k = 0; k < n; ++k) {
        const std::size_t victim = (start + k) % n;
        if (victim == self) continue;
        for (int attempt = 0; attempt < kStealRetries; ++attempt) {
            auto result = workers_[victim]->deque.steal();
            if (result.status == StealStatus::Success) {
                queued_.fetch_sub(1);
                if (self != kNoWorker) workers_[self]->stolen.fetch_add(1, std::memory_order_relaxed);
                return std::unique_ptr<Task>(result.value);
            }
            if (result.status == StealStatus::Empty) break;
            // Lost a race with another thief or the owner: retry this victim.
        }
    }
    return nullptr;
}

void ThreadPool::execute(std::unique_ptr<Task> task, std::size_t self) {
    try {
        (*task)();
    } catch (...) {
        // submit() and post() wrappers never throw; this guards against a
        // throwing destructor of captured state or future misuse.
        report_uncaught(std::current_exception());
    }
    task.reset();  // release captured state before announcing completion

    if (self != kNoWorker) {
        workers_[self]->executed.fetch_add(1, std::memory_order_relaxed);
    } else {
        external_executed_.fetch_add(1, std::memory_order_relaxed);
    }
    finish_one();
}

void ThreadPool::finish_one() noexcept {
    if (in_flight_.fetch_sub(1) == 1) {
        // Became idle: release wait_idle() callers, and draining workers that
        // are parked waiting for in-flight work to reach zero.
        std::lock_guard lock(park_mutex_);
        idle_cv_.notify_all();
        work_cv_.notify_all();
    }
}

bool ThreadPool::should_exit() const noexcept {
    const State state = state_.load();
    return state == State::Cancelling || (state == State::Draining && in_flight_.load() == 0);
}

void ThreadPool::worker_loop(std::size_t index) {
    tls_context = WorkerContext{this, index};

    while (state_.load() != State::Cancelling) {
        if (auto task = find_task(index)) {
            execute(std::move(task), index);
            continue;
        }
        if (should_exit()) break;
        if (queued_.load() > 0) {
            // A task is in transit (counter updated, queue not yet visible, or a
            // steal race was lost): don't park, just give up the time slice.
            std::this_thread::yield();
            continue;
        }

        std::unique_lock lock(park_mutex_);
        sleepers_.fetch_add(1);
        work_cv_.wait(lock, [this] { return queued_.load() > 0 || should_exit(); });
        sleepers_.fetch_sub(1);
    }

    tls_context = WorkerContext{};
}

bool ThreadPool::run_pending_task() {
    const std::size_t self = current_worker_index();
    auto task = find_task(self);
    if (!task) return false;
    execute(std::move(task), self);
    return true;
}

void ThreadPool::wait_idle() {
    if (is_worker_thread()) {
        throw std::logic_error("wait_idle() called from a worker of the same pool would deadlock");
    }
    std::unique_lock lock(park_mutex_);
    idle_cv_.wait(lock, [this] { return in_flight_.load() == 0; });
}

void ThreadPool::shutdown(ShutdownMode mode) {
    if (is_worker_thread()) {
        throw std::logic_error("shutdown() called from a worker of the same pool would self-join");
    }
    std::lock_guard serialize(shutdown_mutex_);
    if (state_.load() == State::Stopped) return;
    stop_and_join(mode == ShutdownMode::Drain ? State::Draining : State::Cancelling);
}

void ThreadPool::stop_and_join(State target) noexcept {
    {
        std::lock_guard lock(global_mutex_);
        state_.store(target);
    }
    {
        std::lock_guard lock(park_mutex_);
        work_cv_.notify_all();
    }
    for (auto& worker : workers_) {
        if (worker->thread.joinable()) worker->thread.join();
    }
    // After join this thread is the only one touching the deques, so it may act
    // as their owner. Only Cancel (or a failed constructor) leaves work behind.
    discard_pending();
    state_.store(State::Stopped);
}

void ThreadPool::discard_pending() noexcept {
    auto discard = [this](std::unique_ptr<Task> task) {
        task.reset();  // destroying a packaged_task breaks its promise
        queued_.fetch_sub(1);
        cancelled_.fetch_add(1, std::memory_order_relaxed);
        finish_one();
    };

    std::deque<std::unique_ptr<Task>> global;
    {
        std::lock_guard lock(global_mutex_);
        global.swap(global_queue_);
    }
    for (auto& task : global) discard(std::move(task));

    for (auto& worker : workers_) {
        while (auto task = worker->deque.pop()) discard(std::unique_ptr<Task>(*task));
    }
}

void ThreadPool::report_uncaught(std::exception_ptr error) noexcept {
    uncaught_.fetch_add(1, std::memory_order_relaxed);
    if (!options_.on_uncaught_exception) return;
    try {
        options_.on_uncaught_exception(std::move(error));
    } catch (...) {
        // A throwing error handler must not take down a worker thread.
    }
}

PoolStats ThreadPool::stats() const {
    PoolStats stats;
    stats.workers.reserve(workers_.size());
    for (const auto& worker : workers_) {
        stats.workers.push_back({worker->executed.load(std::memory_order_relaxed),
                                 worker->stolen.load(std::memory_order_relaxed)});
    }
    stats.executed_by_external_helpers = external_executed_.load(std::memory_order_relaxed);
    stats.cancelled = cancelled_.load(std::memory_order_relaxed);
    stats.uncaught_exceptions = uncaught_.load(std::memory_order_relaxed);
    return stats;
}

}  // namespace workpool
