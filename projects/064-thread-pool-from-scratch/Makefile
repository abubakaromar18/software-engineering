# Thin convenience wrapper around CMake.
BUILD_DIR ?= build
BUILD_TYPE ?= Release
CMAKE_FLAGS ?=
JOBS ?= $(shell nproc 2>/dev/null || echo 4)

.PHONY: all build test run tsan asan clean

all: build

build:
	cmake -S . -B $(BUILD_DIR) -DCMAKE_BUILD_TYPE=$(BUILD_TYPE) $(CMAKE_FLAGS)
	cmake --build $(BUILD_DIR) -j $(JOBS)

test: build
	ctest --test-dir $(BUILD_DIR) --output-on-failure -j $(JOBS)

run: build
	./$(BUILD_DIR)/workpool_demo $(ARGS)

# The test suite under ThreadSanitizer: the real check for a lock-free deque.
tsan:
	$(MAKE) test BUILD_DIR=build-tsan BUILD_TYPE=RelWithDebInfo CMAKE_FLAGS=-DWORKPOOL_SANITIZER=thread

# The test suite under AddressSanitizer + UBSan.
asan:
	$(MAKE) test BUILD_DIR=build-asan BUILD_TYPE=Debug CMAKE_FLAGS=-DWORKPOOL_SANITIZER=address

clean:
	rm -rf build build-tsan build-asan
