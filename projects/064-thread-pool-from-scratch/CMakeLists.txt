cmake_minimum_required(VERSION 3.20)
project(workpool VERSION 1.0.0 DESCRIPTION "Work-stealing thread pool with futures and graceful shutdown" LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)
set(CMAKE_EXPORT_COMPILE_COMMANDS ON)

option(WORKPOOL_BUILD_TESTS "Build the GoogleTest suite" ON)
option(WORKPOOL_BUILD_DEMO "Build the demo executable" ON)
set(WORKPOOL_SANITIZER "" CACHE STRING "Sanitizer to build with: '', 'thread' or 'address'")

find_package(Threads REQUIRED)

# Warning and sanitizer flags for our own targets only (not GoogleTest).
add_library(workpool_project_options INTERFACE)
if(MSVC)
  target_compile_options(workpool_project_options INTERFACE /W4 /permissive-)
else()
  target_compile_options(workpool_project_options INTERFACE
    -Wall -Wextra -Wpedantic -Wshadow -Wconversion -Wsign-conversion -Wnon-virtual-dtor)
  if(WORKPOOL_SANITIZER STREQUAL "thread")
    target_compile_options(workpool_project_options INTERFACE -fsanitize=thread -fno-omit-frame-pointer)
    target_link_options(workpool_project_options INTERFACE -fsanitize=thread)
  elseif(WORKPOOL_SANITIZER STREQUAL "address")
    target_compile_options(workpool_project_options INTERFACE -fsanitize=address,undefined -fno-omit-frame-pointer)
    target_link_options(workpool_project_options INTERFACE -fsanitize=address,undefined)
  elseif(NOT WORKPOOL_SANITIZER STREQUAL "")
    message(FATAL_ERROR "Unknown WORKPOOL_SANITIZER '${WORKPOOL_SANITIZER}'")
  endif()
endif()

add_library(workpool src/thread_pool.cpp)
add_library(workpool::workpool ALIAS workpool)
target_include_directories(workpool PUBLIC
  $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}/include>
  $<INSTALL_INTERFACE:include>)
target_compile_features(workpool PUBLIC cxx_std_20)
target_link_libraries(workpool PUBLIC Threads::Threads PRIVATE workpool_project_options)

if(WORKPOOL_BUILD_DEMO)
  add_executable(workpool_demo demo/main.cpp)
  target_link_libraries(workpool_demo PRIVATE workpool workpool_project_options)
endif()

if(WORKPOOL_BUILD_TESTS)
  enable_testing()
  # Prefer a system GoogleTest, otherwise fetch a pinned release.
  find_package(GTest 1.14 CONFIG QUIET)
  if(NOT GTest_FOUND)
    include(FetchContent)
    FetchContent_Declare(googletest
      GIT_REPOSITORY https://github.com/google/googletest.git
      GIT_TAG b514bdc898e2951020cbdca1304b75f5950d1f59 # v1.15.2
      GIT_SHALLOW FALSE)
    set(INSTALL_GTEST OFF CACHE BOOL "" FORCE)
    set(gtest_force_shared_crt ON CACHE BOOL "" FORCE)
    FetchContent_MakeAvailable(googletest)
  endif()

  add_executable(workpool_tests
    tests/unique_function_test.cpp
    tests/chase_lev_deque_test.cpp
    tests/thread_pool_test.cpp
    tests/shutdown_test.cpp
    tests/parallel_test.cpp)
  target_link_libraries(workpool_tests PRIVATE workpool workpool_project_options GTest::gtest_main)

  include(GoogleTest)
  gtest_discover_tests(workpool_tests DISCOVERY_TIMEOUT 30 PROPERTIES TIMEOUT 60)
endif()
