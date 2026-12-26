#pragma once

#include <stdexcept>

namespace workpool {

// Thrown by submit()/post() once the pool no longer accepts work.
class PoolStoppedError : public std::runtime_error {
public:
    PoolStoppedError() : std::runtime_error("thread pool is shut down and no longer accepts tasks") {}
};

}  // namespace workpool
