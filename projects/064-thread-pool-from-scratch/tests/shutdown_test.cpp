#include "workpool/thread_pool.hpp"

#include <gtest/gtest.h>

#include <atomic>
#include <chrono>
#include <future>
#include <latch>
#include <thread>
#include <vector>

namespace {

using namespace std::chrono_literals;
using workpool::PoolStoppedError;
using workpool::ShutdownMode;
using workpool::ThreadPool;
using workpool::ThreadPoolOptions;

ThreadPoolOptions with_threads(std::size_t n) {
    ThreadPoolOptions options;
    options.threads = n;
    return options;
}

TEST(Shutdown, DrainRunsEveryQueuedTask) {
    std::atomic<int> runs{0};
    ThreadPool pool(with_threads(2));
    for (int i = 0; i < 1000; ++i) pool.post([&] { runs.fetch_add(1); });
    pool.shutdown(ShutdownMode::Drain);
    EXPECT_EQ(runs.load(), 1000);
    EXPECT_FALSE(pool.accepting());
}

TEST(Shutdown, DestructorDrains) {
    std::atomic<int> runs{0};
    {
        ThreadPool pool(with_threads(2));
        for (int i = 0; i < 500; ++i) pool.post([&] { runs.fetch_add(1); });
    }
    EXPECT_EQ(runs.load(), 500);
}

TEST(Shutdown, DrainAllowsRunningTasksToSpawnChildren) {
    std::atomic<int> children{0};
    ThreadPool pool(with_threads(2));
    std::latch started(1);
    pool.post([&] {
        started.count_down();
        std::this_thread::sleep_for(20ms);  // shutdown begins while we sleep
        for (int i = 0; i < 10; ++i) pool.post([&] { children.fetch_add(1); });
    });
    started.wait();
    pool.shutdown(ShutdownMode::Drain);
    EXPECT_EQ(children.load(), 10);
}

TEST(Shutdown, SubmitAfterShutdownThrows) {
    ThreadPool pool(with_threads(1));
    pool.shutdown();
    EXPECT_THROW(pool.submit([] { return 1; }), PoolStoppedError);
    EXPECT_THROW(pool.post([] {}), PoolStoppedError);
}

TEST(Shutdown, IsIdempotent) {
    ThreadPool pool(with_threads(2));
    pool.shutdown(ShutdownMode::Drain);
    EXPECT_NO_THROW(pool.shutdown(ShutdownMode::Cancel));
    EXPECT_NO_THROW(pool.shutdown());
}

TEST(Shutdown, CancelDiscardsQueuedTasksAndBreaksTheirPromises) {
    ThreadPool pool(with_threads(1));
    std::latch release(1);
    std::latch running(1);
    auto blocker = pool.submit([&] {
        running.count_down();
        release.wait();
        return 1;
    });
    running.wait();  // the only worker is now busy

    std::vector<std::future<int>> pending;
    for (int i = 0; i < 20; ++i) pending.push_back(pool.submit([i] { return i; }));

    std::thread canceller([&] { pool.shutdown(ShutdownMode::Cancel); });
    while (pool.accepting()) std::this_thread::yield();  // cancel has been requested
    release.count_down();
    canceller.join();

    EXPECT_EQ(blocker.get(), 1);  // the running task was allowed to finish
    for (auto& f : pending) {
        try {
            f.get();
            FAIL() << "expected broken promise";
        } catch (const std::future_error& e) {
            EXPECT_EQ(e.code(), std::future_errc::broken_promise);
        }
    }
    EXPECT_EQ(pool.stats().cancelled, 20u);
}

TEST(Shutdown, CancelRejectsSpawnsFromRunningTasks) {
    ThreadPool pool(with_threads(1));
    std::latch release(1);
    std::latch running(1);
    auto spawner = pool.submit([&] {
        running.count_down();
        release.wait();
        pool.post([] {});  // pool is cancelling by now
    });
    running.wait();
    std::thread canceller([&] { pool.shutdown(ShutdownMode::Cancel); });
    while (pool.accepting()) std::this_thread::yield();
    release.count_down();
    canceller.join();
    EXPECT_THROW(spawner.get(), PoolStoppedError);
}

TEST(Shutdown, ShutdownFromWorkerIsRejected) {
    ThreadPool pool(with_threads(1));
    auto future = pool.submit([&] { pool.shutdown(); });
    EXPECT_THROW(future.get(), std::logic_error);
}

TEST(Shutdown, ConcurrentShutdownCallersAreSerialized) {
    std::atomic<int> runs{0};
    ThreadPool pool(with_threads(2));
    for (int i = 0; i < 200; ++i) pool.post([&] { runs.fetch_add(1); });
    std::vector<std::thread> callers;
    for (int i = 0; i < 4; ++i) callers.emplace_back([&] { pool.shutdown(); });
    for (auto& t : callers) t.join();
    EXPECT_EQ(runs.load(), 200);
}

TEST(Shutdown, WaitIdleReturnsImmediatelyOnEmptyPool) {
    ThreadPool pool(with_threads(2));
    pool.wait_idle();
    SUCCEED();
}

TEST(Shutdown, WaitIdleWaitsForNestedWork) {
    std::atomic<int> leaves{0};
    ThreadPool pool(with_threads(2));
    pool.post([&] {
        for (int i = 0; i < 50; ++i) {
            pool.post([&] {
                std::this_thread::sleep_for(100us);
                leaves.fetch_add(1);
            });
        }
    });
    pool.wait_idle();
    EXPECT_EQ(leaves.load(), 50);
}

}  // namespace
