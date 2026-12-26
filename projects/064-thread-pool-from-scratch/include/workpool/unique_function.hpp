#pragma once

// A minimal move-only, type-erased callable.
//
// std::function requires copyable targets, which rules out std::packaged_task
// (and any lambda capturing a std::promise or unique_ptr). std::move_only_function
// solves this but only arrives in C++23, so the pool carries its own small
// implementation for the single signature it needs.

#include <concepts>
#include <functional>
#include <memory>
#include <type_traits>
#include <utility>

namespace workpool {

template <class Signature>
class UniqueFunction;

template <class R, class... Args>
class UniqueFunction<R(Args...)> {
public:
    UniqueFunction() noexcept = default;
    UniqueFunction(std::nullptr_t) noexcept {}

    template <class F>
        requires(!std::same_as<std::remove_cvref_t<F>, UniqueFunction> &&
                 std::is_invocable_r_v<R, std::decay_t<F>&, Args...>)
    UniqueFunction(F&& f)  // NOLINT(google-explicit-constructor): mirrors std::function
        : callable_(std::make_unique<Model<std::decay_t<F>>>(std::forward<F>(f))) {}

    UniqueFunction(UniqueFunction&&) noexcept = default;
    UniqueFunction& operator=(UniqueFunction&&) noexcept = default;
    UniqueFunction(const UniqueFunction&) = delete;
    UniqueFunction& operator=(const UniqueFunction&) = delete;
    ~UniqueFunction() = default;

    explicit operator bool() const noexcept { return static_cast<bool>(callable_); }

    R operator()(Args... args) {
        if (!callable_) throw std::bad_function_call{};
        return callable_->invoke(std::forward<Args>(args)...);
    }

private:
    struct Concept {
        virtual ~Concept() = default;
        virtual R invoke(Args&&... args) = 0;
    };

    template <class F>
    struct Model final : Concept {
        template <class G>
        explicit Model(G&& g) : fn(std::forward<G>(g)) {}
        R invoke(Args&&... args) override { return std::invoke(fn, std::forward<Args>(args)...); }
        F fn;
    };

    std::unique_ptr<Concept> callable_;
};

}  // namespace workpool
