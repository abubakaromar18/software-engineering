#include "workpool/thread_pool.hpp"

#include <gtest/gtest.h>

#include <atomic>
#include <chrono>
#include <latch>
#include <memory>
#include <mutex>
#include <set>
#include <stdexcept>
#include <string>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;
using workpool::PoolStoppedError;
using workpool::ThreadPool;
using workpool::ThreadPoolOptions;

ThreadPoolOptions with_threads(std::size_t n) {
    ThreadPoolOptions options;
    options.threads = n;
    return options;
}

TEST(ThreadPool, DefaultsToAtLeastOneThread) {
    ThreadPool pool;
    EXPECT_GE(pool.thread_count(), 1u);
    EXPECT_TRUE(pool.accepting());
}

TEST(ThreadPool, SubmitReturnsValue) {
    ThreadPool pool(with_threads(2));
    auto future = pool.submit([] { return 6 * 7; });
    EXPECT_EQ(future.get(), 42);
}

TEST(ThreadPool, SubmitBindsArgumentsByDecayCopy) {
    ThreadPool pool(with_threads(2));
    std::string prefix = "id-";
    auto future = pool.submit([](const std::string& p, int n) { return p + std::to_string(n); }, prefix, 5);
    prefix = "changed";
    EXPECT_EQ(future.get(), "id-5");
}

TEST(ThreadPool, SubmitAcceptsMoveOnlyArguments) {
    ThreadPool pool(with_threads(1));
    auto future = pool.submit([](std::unique_ptr<int> p) { return *p * 2; }, std::make_unique<int>(21));
    EXPECT_EQ(future.get(), 42);
}

TEST(ThreadPool, VoidTasks) {
    ThreadPool pool(with_threads(2));
    std::atomic<int> hits{0};
    auto future = pool.submit([&] { hits.fetch_add(1); });
    future.get();
    EXPECT_EQ(hits.load(), 1);
}

TEST(ThreadPool, ExceptionsPropagateThroughFuture) {
    ThreadPool pool(with_threads(2));
    auto future = pool.submit([]() -> int { throw std::runtime_error("boom"); });
    EXPECT_THROW(future.get(), std::runtime_error);
    EXPECT_EQ(pool.stats().uncaught_exceptions, 0u);
}

TEST(ThreadPool, PostedExceptionsReachHandler) {
    std::mutex mutex;
    std::vector<std::string> messages;
    ThreadPoolOptions options = with_threads(2);
    options.on_uncaught_exception = [&](std::exception_ptr error) {
        try {
            std::rethrow_exception(error);
        } catch (const std::exception& e) {
            std::lock_guard lock(mutex);
            messages.emplace_back(e.what());
        }
    };
    ThreadPool pool(std::move(options));
    pool.post([] { throw std::runtime_error("posted failure"); });
    pool.wait_idle();
    ASSERT_EQ(messages.size(), 1u);
    EXPECT_EQ(messages[0], "posted failure");
    EXPECT_EQ(pool.stats().uncaught_exceptions, 1u);
}

TEST(ThreadPool, ThrowingErrorHandlerDoesNotKillWorker) {
    ThreadPoolOptions options = with_threads(1);
    options.on_uncaught_exception = [](std::exception_ptr) { throw std::logic_error("handler"); };
    ThreadPool pool(std::move(options));
    pool.post([] { throw 1; });
    EXPECT_EQ(pool.submit([] { return 7; }).get(), 7);  // the single worker survived
}

TEST(ThreadPool, RunsManyTasksExactlyOnce) {
    ThreadPool pool(with_threads(4));
    constexpr int kTasks = 10'000;
    std::vector<std::atomic<int>> runs(kTasks);
    for (int i = 0; i < kTasks; ++i) {
        pool.post([&runs, i] { runs[static_cast<std::size_t>(i)].fetch_add(1); });
    }
    pool.wait_idle();
    for (int i = 0; i < kTasks; ++i) ASSERT_EQ(runs[static_cast<std::size_t>(i)].load(), 1);
    EXPECT_EQ(pool.stats().total_executed(), static_cast<std::uint64_t>(kTasks));
}

TEST(ThreadPool, UsesMultipleThreads) {
    constexpr std::size_t kThreads = 3;
    ThreadPool pool(with_threads(kThreads));
    // Each task blocks until all have started, so they must run on distinct threads.
    std::latch all_started(kThreads);
    std::mutex mutex;
    std::set<std::thread::id> ids;
    std::vector<std::future<void>> futures;
    for (std::size_t i = 0; i < kThreads; ++i) {
        futures.push_back(pool.submit([&] {
            {
                std::lock_guard lock(mutex);
                ids.insert(std::this_thread::get_id());
            }
            all_started.arrive_and_wait();
        }));
    }
    for (auto& f : futures) f.get();
    EXPECT_EQ(ids.size(), kThreads);
}

TEST(ThreadPool, IsWorkerThreadDistinguishesPools) {
    ThreadPool a(with_threads(1));
    ThreadPool b(with_threads(1));
    EXPECT_FALSE(a.is_worker_thread());
    EXPECT_TRUE(a.submit([&] { return a.is_worker_thread(); }).get());
    EXPECT_FALSE(a.submit([&] { return b.is_worker_thread(); }).get());
}

TEST(ThreadPool, NestedSubmissionsAreStolenByIdleWorkers) {
    ThreadPool pool(with_threads(4));
    // One root task fans out children into its own deque; with the root busy
    // waiting, the other workers can only get them by stealing.
    auto root = pool.submit([&pool] {
        std::vector<std::future<void>> children;
        for (int i = 0; i < 64; ++i) {
            children.push_back(pool.submit([] { std::this_thread::sleep_for(200us); }));
        }
        for (auto& c : children) pool.await(c);
    });
    root.get();
    EXPECT_GT(pool.stats().total_stolen(), 0u);
}

// Recursive fork/join on a single worker: without help-while-waiting the
// first await() would block the only thread forever.
long long fib(ThreadPool& pool, int n) {
    if (n < 2) return n;
    if (n < 12) return fib(pool, n - 1) + fib(pool, n - 2);
    auto right = pool.submit([&pool, n] { return fib(pool, n - 2); });
    const long long left = fib(pool, n - 1);
    return left + pool.await(right);
}

TEST(ThreadPool, AwaitHelpsInsteadOfDeadlockingOnOneThread) {
    ThreadPool pool(with_threads(1));
    EXPECT_EQ(pool.submit([&pool] { return fib(pool, 22); }).get(), 17711);
}

TEST(ThreadPool, RecursiveForkJoinOnManyThreads) {
    ThreadPool pool(with_threads(4));
    EXPECT_EQ(pool.submit([&pool] { return fib(pool, 25); }).get(), 75025);
}

TEST(ThreadPool, ExternalThreadCanHelpWithRunPendingTask) {
    ThreadPool pool(with_threads(1));
    std::latch release(1);
    std::latch running(1);
    auto blocker = pool.submit([&] {  // occupy the only worker
        running.count_down();
        release.wait();
    });
    running.wait();
    auto queued = pool.submit([] { return 5; });
    while (queued.wait_for(0s) != std::future_status::ready) {
        if (!pool.run_pending_task()) std::this_thread::yield();
    }
    EXPECT_EQ(queued.get(), 5);
    release.count_down();
    blocker.get();
    EXPECT_GE(pool.stats().executed_by_external_helpers, 1u);
}

TEST(ThreadPool, RunPendingTaskReturnsFalseWhenNothingQueued) {
    ThreadPool pool(with_threads(1));
    pool.wait_idle();
    EXPECT_FALSE(pool.run_pending_task());
}

TEST(ThreadPool, WaitIdleFromWorkerIsRejected) {
    ThreadPool pool(with_threads(1));
    auto future = pool.submit([&] { pool.wait_idle(); });
    EXPECT_THROW(future.get(), std::logic_error);
}

TEST(ThreadPool, ConcurrentExternalSubmitters) {
    ThreadPool pool(with_threads(3));
    std::atomic<long> sum{0};
    std::vector<std::thread> producers;
    for (int p = 0; p < 4; ++p) {
        producers.emplace_back([&] {
            for (int i = 1; i <= 1000; ++i) pool.post([&sum, i] { sum.fetch_add(i); });
        });
    }
    for (auto& t : producers) t.join();
    pool.wait_idle();
    EXPECT_EQ(sum.load(), 4L * 1000 * 1001 / 2);
}

TEST(ThreadPool, SmallDequeCapacityGrowsUnderLoad) {
    ThreadPoolOptions options = with_threads(2);
    options.deque_capacity = 2;
    ThreadPool pool(std::move(options));
    auto total = pool.submit([&pool] {
        std::vector<std::future<int>> parts;
        for (int i = 0; i < 500; ++i) parts.push_back(pool.submit([i] { return i; }));
        int acc = 0;
        for (auto& p : parts) acc += pool.await(p);
        return acc;
    });
    EXPECT_EQ(total.get(), 499 * 500 / 2);
}

TEST(ThreadPool, InvalidDequeCapacityIsRejected) {
    ThreadPoolOptions options = with_threads(1);
    options.deque_capacity = 100;
    EXPECT_THROW(ThreadPool{std::move(options)}, std::invalid_argument);
}

}  // namespace
