#pragma once

// Fork/join algorithms built on ThreadPool.
//
// Both split the index range recursively: the right half is submitted (landing
// in the current worker's deque, where idle workers can steal it) while the
// current task keeps working on the left half, then awaits the right half,
// helping with other work in the meantime. Recursive halving means the oldest
// task in a deque is always the largest remaining chunk, which is exactly what
// thieves take, so load balances itself without any up-front partitioning.

#include "workpool/thread_pool.hpp"

#include <concepts>
#include <exception>
#include <functional>
#include <optional>
#include <stdexcept>
#include <type_traits>
#include <utility>

namespace workpool {

namespace detail {

template <std::integral Index>
void validate_grain(Index grain) {
    if (grain < 1) throw std::invalid_argument("grain must be at least 1");
}

// Runs `left` inline and `right` as a pool task, always waiting for `right`
// before returning. Waiting even when `left` throws matters: `right` may hold
// references into the caller's frame.
template <class Left, class Right>
auto fork_join(ThreadPool& pool, Left&& left, Right&& right) {
    auto right_future = pool.submit(std::forward<Right>(right));
    std::exception_ptr left_error;
    if constexpr (std::is_void_v<std::invoke_result_t<Left>>) {
        try {
            std::invoke(left);
        } catch (...) {
            left_error = std::current_exception();
        }
        try {
            pool.await(right_future);
        } catch (...) {
            if (!left_error) left_error = std::current_exception();
        }
        if (left_error) std::rethrow_exception(left_error);
    } else {
        using L = std::invoke_result_t<Left>;
        std::optional<L> left_value;
        try {
            left_value.emplace(std::invoke(left));
        } catch (...) {
            left_error = std::current_exception();
        }
        if (left_error) {
            try {
                pool.await(right_future);
            } catch (...) {
                // The left-hand error wins; the right-hand one is dropped.
            }
            std::rethrow_exception(left_error);
        }
        auto right_value = pool.await(right_future);
        return std::pair<L, decltype(right_value)>{std::move(*left_value), std::move(right_value)};
    }
}

template <std::integral Index, class Fn>
void parallel_for_impl(ThreadPool& pool, Index first, Index last, Fn& fn, Index grain) {
    if (last - first <= grain) {
        for (Index i = first; i < last; ++i) std::invoke(fn, i);
        return;
    }
    const Index mid = first + (last - first) / 2;
    fork_join(
        pool, [&] { parallel_for_impl(pool, first, mid, fn, grain); },
        [&pool, mid, last, &fn, grain] { parallel_for_impl(pool, mid, last, fn, grain); });
}

template <std::integral Index, class T, class Reduce, class Transform>
T transform_reduce_impl(ThreadPool& pool, Index first, Index last, const T& identity,
                        Reduce& reduce, Transform& transform, Index grain) {
    if (last - first <= grain) {
        T acc = identity;
        for (Index i = first; i < last; ++i) acc = std::invoke(reduce, std::move(acc), std::invoke(transform, i));
        return acc;
    }
    const Index mid = first + (last - first) / 2;
    auto [left, right] = fork_join(
        pool,
        [&] { return transform_reduce_impl(pool, first, mid, identity, reduce, transform, grain); },
        [&pool, mid, last, &identity, &reduce, &transform, grain] {
            return transform_reduce_impl(pool, mid, last, identity, reduce, transform, grain);
        });
    return std::invoke(reduce, std::move(left), std::move(right));
}

// Runs `body` as a task and waits for it. If the caller is already a worker of
// this pool the body runs inline (no point in a round trip through a queue).
template <class Body>
auto run_in_pool(ThreadPool& pool, Body&& body) {
    if (pool.is_worker_thread()) return std::invoke(std::forward<Body>(body));
    auto future = pool.submit(std::forward<Body>(body));
    return future.get();
}

}  // namespace detail

// Calls fn(i) for every i in [first, last). Chunks of at most `grain` indices
// run sequentially. fn must be safe to call concurrently for distinct indices.
template <std::integral Index, class Fn>
    requires std::invocable<Fn&, Index>
void parallel_for(ThreadPool& pool, Index first, Index last, Fn&& fn,
                  std::type_identity_t<Index> grain = 1) {
    detail::validate_grain(grain);
    if (first >= last) return;
    detail::run_in_pool(pool, [&] { detail::parallel_for_impl(pool, first, last, fn, grain); });
}

// Returns reduce(... reduce(identity, transform(first)) ..., transform(last - 1)).
// `reduce` must be associative and `identity` its neutral element, because the
// grouping of the operations depends on how the range is split.
template <std::integral Index, class T, class Reduce, class Transform>
    requires std::invocable<Transform&, Index>
T parallel_transform_reduce(ThreadPool& pool, Index first, Index last, T identity, Reduce&& reduce,
                            Transform&& transform, std::type_identity_t<Index> grain = 1) {
    detail::validate_grain(grain);
    if (first >= last) return identity;
    return detail::run_in_pool(pool, [&] {
        return detail::transform_reduce_impl(pool, first, last, identity, reduce, transform, grain);
    });
}

}  // namespace workpool
