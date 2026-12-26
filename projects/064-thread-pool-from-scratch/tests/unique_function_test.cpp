#include "workpool/unique_function.hpp"

#include <gtest/gtest.h>

#include <future>
#include <memory>
#include <string>

namespace {

using workpool::UniqueFunction;

TEST(UniqueFunction, DefaultIsEmptyAndThrowsWhenCalled) {
    UniqueFunction<int()> fn;
    EXPECT_FALSE(fn);
    EXPECT_THROW(fn(), std::bad_function_call);
}

TEST(UniqueFunction, HoldsMoveOnlyCallable) {
    auto owned = std::make_unique<int>(41);
    UniqueFunction<int()> fn = [p = std::move(owned)] { return *p + 1; };
    ASSERT_TRUE(fn);
    EXPECT_EQ(fn(), 42);
}

TEST(UniqueFunction, ForwardsArguments) {
    UniqueFunction<std::string(std::string, int)> fn = [](std::string s, int n) {
        return s + std::to_string(n);
    };
    EXPECT_EQ(fn("task-", 7), "task-7");
}

TEST(UniqueFunction, MoveTransfersOwnership) {
    UniqueFunction<int()> a = [] { return 3; };
    UniqueFunction<int()> b = std::move(a);
    EXPECT_FALSE(a);  // NOLINT(bugprone-use-after-move): moved-from state is specified
    EXPECT_EQ(b(), 3);
}

TEST(UniqueFunction, WrapsPackagedTask) {
    std::packaged_task<int()> task([] { return 9; });
    auto future = task.get_future();
    UniqueFunction<void()> fn = std::move(task);
    fn();
    EXPECT_EQ(future.get(), 9);
}

TEST(UniqueFunction, MutableStatePersistsAcrossCalls) {
    UniqueFunction<int()> counter = [n = 0]() mutable { return ++n; };
    counter();
    counter();
    EXPECT_EQ(counter(), 3);
}

}  // namespace
