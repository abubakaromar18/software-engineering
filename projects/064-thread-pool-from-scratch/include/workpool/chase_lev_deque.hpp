#pragma once

// Lock-free work-stealing deque (Chase & Lev, SPAA 2005), using the C11/C++11
// memory-model formulation from Lê, Pop, Cohen & Zappa Nardelli,
// "Correct and Efficient Work-Stealing for Weak Memory Models" (PPoPP 2013).
//
// Exactly one thread, the *owner*, may call push() and pop(); they work on the
// bottom end in LIFO order. Any number of other threads may call steal(), which
// takes from the top end in FIFO order. The owner therefore works depth-first on
// its newest (cache-hot, usually smallest) tasks while thieves take the oldest
// (usually largest) chunks of work.
//
// Departures from the paper, both deliberate:
//  * The paper's stand-alone atomic_thread_fence calls are folded into the
//    orderings of the surrounding operations (seq_cst store/load pairs).
//    ThreadSanitizer does not model stand-alone fences and reports false races
//    on the fence-based version; the folded form is equally correct and only
//    marginally more expensive on x86/ARM.
//  * When the ring grows, the old buffer is retired rather than freed, because a
//    concurrent thief may still be reading from it. Retired buffers are freed
//    with the deque. Growth doubles capacity, so retained memory is bounded by
//    the size of the live buffer (a geometric series), with no need for hazard
//    pointers or epochs.

#include <atomic>
#include <cstddef>
#include <cstdint>
#include <memory>
#include <optional>
#include <stdexcept>
#include <type_traits>
#include <vector>

namespace workpool {

enum class StealStatus { Success, Empty, Lost };

template <class T>
struct StealResult {
    StealStatus status;
    T value{};  // valid only when status == Success
};

template <class T>
    requires std::is_trivially_copyable_v<T> && std::atomic<T>::is_always_lock_free
class ChaseLevDeque {
public:
    explicit ChaseLevDeque(std::size_t initial_capacity = 256) {
        if (initial_capacity < 2 || (initial_capacity & (initial_capacity - 1)) != 0) {
            throw std::invalid_argument("ChaseLevDeque capacity must be a power of two >= 2");
        }
        auto ring = std::make_unique<Ring>(static_cast<std::int64_t>(initial_capacity));
        ring_.store(ring.get(), std::memory_order_relaxed);
        rings_.push_back(std::move(ring));
    }

    ChaseLevDeque(const ChaseLevDeque&) = delete;
    ChaseLevDeque& operator=(const ChaseLevDeque&) = delete;

    // Owner only. Never fails: the ring grows when full.
    void push(T value) {
        const std::int64_t b = bottom_.load(std::memory_order_relaxed);
        const std::int64_t t = top_.load(std::memory_order_acquire);
        Ring* ring = ring_.load(std::memory_order_relaxed);
        if (b - t > ring->capacity - 1) ring = grow(ring, t, b);
        ring->put(b, value);
        // Release publishes the slot write to any thief that observes the new bottom.
        bottom_.store(b + 1, std::memory_order_release);
    }

    // Owner only. Takes the most recently pushed element.
    std::optional<T> pop() {
        const std::int64_t b = bottom_.load(std::memory_order_relaxed) - 1;
        Ring* ring = ring_.load(std::memory_order_relaxed);
        // The seq_cst store/load pair forbids the store to bottom being reordered
        // after the load of top (the store-load ordering the paper's fence provides).
        bottom_.store(b, std::memory_order_seq_cst);
        std::int64_t t = top_.load(std::memory_order_seq_cst);

        if (t > b) {  // deque was empty
            bottom_.store(b + 1, std::memory_order_relaxed);
            return std::nullopt;
        }
        T value = ring->get(b);
        if (t == b) {
            // Last element: race against thieves for it via top.
            const bool won = top_.compare_exchange_strong(t, t + 1, std::memory_order_seq_cst,
                                                          std::memory_order_relaxed);
            bottom_.store(b + 1, std::memory_order_relaxed);
            if (!won) return std::nullopt;
        }
        return value;
    }

    // Any thread. Takes the oldest element. Lost means another thread won a race
    // for the same element; the caller may simply retry or try another victim.
    StealResult<T> steal() {
        std::int64_t t = top_.load(std::memory_order_seq_cst);
        const std::int64_t b = bottom_.load(std::memory_order_seq_cst);
        if (t >= b) return {StealStatus::Empty};

        Ring* ring = ring_.load(std::memory_order_acquire);
        T value = ring->get(t);
        if (!top_.compare_exchange_strong(t, t + 1, std::memory_order_seq_cst,
                                          std::memory_order_relaxed)) {
            return {StealStatus::Lost};
        }
        return {StealStatus::Success, value};
    }

    // Approximate; exact only when no other thread is operating on the deque.
    [[nodiscard]] std::size_t size_approx() const noexcept {
        const std::int64_t b = bottom_.load(std::memory_order_relaxed);
        const std::int64_t t = top_.load(std::memory_order_relaxed);
        return b > t ? static_cast<std::size_t>(b - t) : 0;
    }

    [[nodiscard]] bool empty_approx() const noexcept { return size_approx() == 0; }

    [[nodiscard]] std::size_t capacity() const noexcept {
        return static_cast<std::size_t>(ring_.load(std::memory_order_relaxed)->capacity);
    }

private:
    struct Ring {
        explicit Ring(std::int64_t cap)
            : capacity(cap), mask(cap - 1), slots(std::make_unique<std::atomic<T>[]>(static_cast<std::size_t>(cap))) {}

        void put(std::int64_t i, T v) noexcept { slot(i).store(v, std::memory_order_relaxed); }
        T get(std::int64_t i) const noexcept { return slot(i).load(std::memory_order_relaxed); }

        std::atomic<T>& slot(std::int64_t i) const noexcept {
            return slots[static_cast<std::size_t>(i & mask)];
        }

        const std::int64_t capacity;
        const std::int64_t mask;
        std::unique_ptr<std::atomic<T>[]> slots;
    };

    Ring* grow(Ring* old, std::int64_t t, std::int64_t b) {
        auto bigger = std::make_unique<Ring>(old->capacity * 2);
        for (std::int64_t i = t; i < b; ++i) bigger->put(i, old->get(i));
        Ring* raw = bigger.get();
        rings_.push_back(std::move(bigger));  // owner-only, so no lock needed
        ring_.store(raw, std::memory_order_release);
        return raw;
    }

    // top and bottom are written by different threads; keep them on separate
    // cache lines to avoid false sharing between the owner and thieves.
    alignas(64) std::atomic<std::int64_t> top_{0};
    alignas(64) std::atomic<std::int64_t> bottom_{0};
    alignas(64) std::atomic<Ring*> ring_{nullptr};
    std::vector<std::unique_ptr<Ring>> rings_;  // live ring + retired rings
};

}  // namespace workpool
