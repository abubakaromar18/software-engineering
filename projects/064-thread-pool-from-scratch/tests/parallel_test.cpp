#include "workpool/parallel.hpp"

#include <gtest/gtest.h>

#include <atomic>
#include <cstdint>
#include <numeric>
#include <stdexcept>
#include <string>
#include <vector>

namespace {

using workpool::parallel_for;
using workpool::parallel_transform_reduce;
using workpool::ThreadPool;
using workpool::ThreadPoolOptions;

ThreadPoolOptions with_threads(std::size_t n) {
    ThreadPoolOptions options;
    options.threads = n;
    return options;
}

TEST(ParallelFor, VisitsEveryIndexOnce) {
    ThreadPool pool(with_threads(4));
    std::vector<std::atomic<int>> hits(10'007);
    parallel_for(pool, std::size_t{0}, hits.size(), [&](std::size_t i) { hits[i].fetch_add(1); }, 64);
    for (const auto& h : hits) ASSERT_EQ(h.load(), 1);
}

TEST(ParallelFor, EmptyAndReversedRangesDoNothing) {
    ThreadPool pool(with_threads(2));
    int calls = 0;
    parallel_for(pool, 5, 5, [&](int) { ++calls; });
    parallel_for(pool, 9, 3, [&](int) { ++calls; });
    EXPECT_EQ(calls, 0);
}

TEST(ParallelFor, RejectsZeroGrain) {
    ThreadPool pool(with_threads(1));
    EXPECT_THROW(parallel_for(pool, 0, 10, [](int) {}, 0), std::invalid_argument);
}

TEST(ParallelFor, PropagatesExceptionAfterAllChunksFinish) {
    ThreadPool pool(with_threads(3));
    std::atomic<int> visited{0};
    EXPECT_THROW(parallel_for(pool, 0, 1000,
                              [&](int i) {
                                  visited.fetch_add(1);
                                  if (i == 777) throw std::runtime_error("bad index");
                              },
                              16),
                 std::runtime_error);
    pool.wait_idle();  // nothing may still be running against the dead lambda
    EXPECT_GT(visited.load(), 0);
}

TEST(ParallelFor, WorksFromInsideAWorker) {
    ThreadPool pool(with_threads(2));
    auto total = pool.submit([&pool] {
        std::atomic<long> sum{0};
        parallel_for(pool, 1, 101, [&](int i) { sum.fetch_add(i); }, 8);
        return sum.load();
    });
    EXPECT_EQ(total.get(), 5050);
}

TEST(ParallelFor, NestedParallelLoopsOnSingleThreadDoNotDeadlock) {
    ThreadPool pool(with_threads(1));
    std::atomic<int> cells{0};
    parallel_for(pool, 0, 8, [&](int) {
        parallel_for(pool, 0, 8, [&](int) { cells.fetch_add(1); });
    });
    EXPECT_EQ(cells.load(), 64);
}

TEST(ParallelTransformReduce, SumsSquares) {
    ThreadPool pool(with_threads(4));
    const std::int64_t n = 100'000;
    const auto result = parallel_transform_reduce(
        pool, std::int64_t{0}, n, std::int64_t{0}, std::plus<>{},
        [](std::int64_t i) { return i * i; }, 1024);
    EXPECT_EQ(result, (n - 1) * n * (2 * n - 1) / 6);
}

TEST(ParallelTransformReduce, EmptyRangeReturnsIdentity) {
    ThreadPool pool(with_threads(2));
    EXPECT_EQ(parallel_transform_reduce(pool, 0, 0, 42, std::plus<>{}, [](int i) { return i; }), 42);
}

TEST(ParallelTransformReduce, PreservesOrderForAssociativeNonCommutativeOps) {
    ThreadPool pool(with_threads(4));
    const std::string result = parallel_transform_reduce(
        pool, 0, 26, std::string{}, [](std::string a, const std::string& b) { return a + b; },
        [](int i) { return std::string(1, static_cast<char>('a' + i)); }, 2);
    EXPECT_EQ(result, "abcdefghijklmnopqrstuvwxyz");
}

TEST(ParallelTransformReduce, PropagatesExceptions) {
    ThreadPool pool(with_threads(2));
    EXPECT_THROW(parallel_transform_reduce(pool, 0, 100, 0, std::plus<>{},
                                           [](int i) {
                                               if (i == 50) throw std::out_of_range("50");
                                               return i;
                                           }),
                 std::out_of_range);
}

}  // namespace
