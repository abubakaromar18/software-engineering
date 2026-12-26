#include "workpool/chase_lev_deque.hpp"

#include <gtest/gtest.h>

#include <algorithm>
#include <atomic>
#include <cstdint>
#include <numeric>
#include <thread>
#include <vector>

namespace {

using workpool::ChaseLevDeque;
using workpool::StealStatus;

TEST(ChaseLevDeque, RejectsNonPowerOfTwoCapacity) {
    EXPECT_THROW(ChaseLevDeque<int>(3), std::invalid_argument);
    EXPECT_THROW(ChaseLevDeque<int>(0), std::invalid_argument);
    EXPECT_NO_THROW(ChaseLevDeque<int>(2));
}

TEST(ChaseLevDeque, EmptyPopAndSteal) {
    ChaseLevDeque<int> deque(4);
    EXPECT_FALSE(deque.pop().has_value());
    EXPECT_EQ(deque.steal().status, StealStatus::Empty);
    EXPECT_TRUE(deque.empty_approx());
}

TEST(ChaseLevDeque, OwnerPopsLifo) {
    ChaseLevDeque<int> deque(4);
    for (int i = 1; i <= 3; ++i) deque.push(i);
    EXPECT_EQ(deque.pop(), 3);
    EXPECT_EQ(deque.pop(), 2);
    EXPECT_EQ(deque.pop(), 1);
    EXPECT_FALSE(deque.pop());
}

TEST(ChaseLevDeque, ThiefStealsFifo) {
    ChaseLevDeque<int> deque(4);
    for (int i = 1; i <= 3; ++i) deque.push(i);
    auto first = deque.steal();
    ASSERT_EQ(first.status, StealStatus::Success);
    EXPECT_EQ(first.value, 1);
    EXPECT_EQ(deque.pop(), 3);
    EXPECT_EQ(deque.steal().value, 2);
    EXPECT_EQ(deque.steal().status, StealStatus::Empty);
}

TEST(ChaseLevDeque, GrowsPreservingOrder) {
    ChaseLevDeque<int> deque(2);
    for (int i = 0; i < 1000; ++i) deque.push(i);
    EXPECT_GE(deque.capacity(), 1000u);
    EXPECT_EQ(deque.size_approx(), 1000u);
    EXPECT_EQ(deque.steal().value, 0);
    for (int i = 999; i >= 1; --i) ASSERT_EQ(deque.pop(), i);
}

TEST(ChaseLevDeque, WrapsAroundRingWithoutGrowing) {
    ChaseLevDeque<int> deque(4);
    for (int round = 0; round < 100; ++round) {
        deque.push(round);
        deque.push(round + 1000);
        EXPECT_EQ(deque.steal().value, round);
        EXPECT_EQ(deque.pop(), round + 1000);
    }
    EXPECT_EQ(deque.capacity(), 4u);
}

// Stress test: one owner interleaving push/pop with several thieves. Every
// pushed value must be taken exactly once, by somebody.
TEST(ChaseLevDeque, ConcurrentOwnerAndThievesTakeEachItemExactlyOnce) {
    constexpr std::int64_t kItems = 200'000;
    constexpr int kThieves = 3;
    ChaseLevDeque<std::int64_t> deque(8);  // small, to exercise growth under contention

    std::vector<std::atomic<int>> seen(kItems);
    std::atomic<bool> done{false};
    std::atomic<std::int64_t> taken{0};

    auto record = [&](std::int64_t v) {
        seen[static_cast<std::size_t>(v)].fetch_add(1, std::memory_order_relaxed);
        taken.fetch_add(1, std::memory_order_relaxed);
    };

    std::vector<std::thread> thieves;
    for (int t = 0; t < kThieves; ++t) {
        thieves.emplace_back([&] {
            while (!done.load(std::memory_order_acquire) || !deque.empty_approx()) {
                auto r = deque.steal();
                if (r.status == StealStatus::Success) record(r.value);
            }
        });
    }

    for (std::int64_t i = 0; i < kItems; ++i) {
        deque.push(i);
        if (i % 3 == 0) {
            if (auto v = deque.pop()) record(*v);
        }
    }
    while (auto v = deque.pop()) record(*v);
    done.store(true, std::memory_order_release);
    for (auto& t : thieves) t.join();

    EXPECT_EQ(taken.load(), kItems);
    for (std::int64_t i = 0; i < kItems; ++i) {
        ASSERT_EQ(seen[static_cast<std::size_t>(i)].load(), 1) << "item " << i;
    }
}

}  // namespace
