// workpool demo: runs a few workloads on the pool and prints timings and
// per-worker scheduling statistics.
//
//   workpool_demo [--threads N] [--fib N] [--size N]

#include "workpool/parallel.hpp"
#include "workpool/thread_pool.hpp"

#include <charconv>
#include <chrono>
#include <complex>
#include <cstdint>
#include <cstdlib>
#include <iomanip>
#include <iostream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace {

struct Config {
    std::size_t threads = 0;
    int fib_n = 32;
    int image_size = 1024;
};

int parse_int(std::string_view flag, std::string_view text, int min) {
    int value = 0;
    const auto [end, ec] = std::from_chars(text.data(), text.data() + text.size(), value);
    if (ec != std::errc{} || end != text.data() + text.size() || value < min) {
        throw std::invalid_argument(std::string(flag) + " expects an integer >= " + std::to_string(min));
    }
    return value;
}

Config parse_args(int argc, char** argv) {
    Config config;
    for (int i = 1; i < argc; ++i) {
        const std::string_view arg = argv[i];
        if (arg == "--help" || arg == "-h") {
            std::cout << "usage: workpool_demo [--threads N] [--fib N] [--size N]\n";
            std::exit(0);
        }
        if (i + 1 >= argc) throw std::invalid_argument("missing value for " + std::string(arg));
        const std::string_view value = argv[++i];
        if (arg == "--threads") {
            config.threads = static_cast<std::size_t>(parse_int(arg, value, 1));
        } else if (arg == "--fib") {
            config.fib_n = parse_int(arg, value, 0);
        } else if (arg == "--size") {
            config.image_size = parse_int(arg, value, 1);
        } else {
            throw std::invalid_argument("unknown option " + std::string(arg));
        }
    }
    return config;
}

template <class Fn>
auto timed(Fn&& fn) {
    const auto start = std::chrono::steady_clock::now();
    auto result = fn();
    const auto elapsed = std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - start);
    return std::pair{result, elapsed.count()};
}

long long fib_sequential(int n) { return n < 2 ? n : fib_sequential(n - 1) + fib_sequential(n - 2); }

// Fork/join Fibonacci: spawn one branch, compute the other, await. Below the
// cutoff the task overhead outweighs the work, so recurse sequentially.
long long fib_parallel(workpool::ThreadPool& pool, int n) {
    constexpr int kCutoff = 20;
    if (n < kCutoff) return fib_sequential(n);
    auto right = pool.submit([&pool, n] { return fib_parallel(pool, n - 2); });
    const long long left = fib_parallel(pool, n - 1);
    return left + pool.await(right);
}

// Escape-time iterations for one pixel. Rows near the set's centre are far more
// expensive than edge rows, which makes static partitioning unbalanced and
// shows off dynamic load balancing.
std::uint64_t mandelbrot_row(int y, int size) {
    constexpr int kMaxIterations = 500;
    std::uint64_t iterations = 0;
    for (int x = 0; x < size; ++x) {
        const std::complex<double> c(-2.0 + 3.0 * x / size, -1.5 + 3.0 * y / size);
        std::complex<double> z = 0;
        int i = 0;
        while (i < kMaxIterations && std::norm(z) <= 4.0) {
            z = z * z + c;
            ++i;
        }
        iterations += static_cast<std::uint64_t>(i);
    }
    return iterations;
}

void print_stats(const workpool::PoolStats& stats) {
    std::cout << "  worker  executed    stolen\n";
    for (std::size_t i = 0; i < stats.workers.size(); ++i) {
        std::cout << "  " << std::setw(6) << i << std::setw(10) << stats.workers[i].executed
                  << std::setw(10) << stats.workers[i].stolen << '\n';
    }
    std::cout << "  total   " << std::setw(8) << stats.total_executed() << std::setw(10)
              << stats.total_stolen() << '\n';
}

void report(std::string_view name, double sequential_ms, double parallel_ms) {
    std::cout << std::fixed << std::setprecision(1) << "  " << name << ": sequential " << sequential_ms
              << " ms, pool " << parallel_ms << " ms, speed-up " << std::setprecision(2)
              << sequential_ms / parallel_ms << "x\n";
}

void run(const Config& config) {
    workpool::ThreadPoolOptions options;
    options.threads = config.threads;
    workpool::ThreadPool pool(std::move(options));
    std::cout << "workpool demo with " << pool.thread_count() << " worker thread(s)\n\n";

    std::cout << "[1] recursive fork/join: fib(" << config.fib_n << ")\n";
    const auto [fib_seq, fib_seq_ms] = timed([&] { return fib_sequential(config.fib_n); });
    const auto [fib_par, fib_par_ms] = timed([&] {
        return pool.submit([&pool, n = config.fib_n] { return fib_parallel(pool, n); }).get();
    });
    if (fib_seq != fib_par) throw std::logic_error("fib results disagree");
    std::cout << "  result " << fib_par << '\n';
    report("fib", fib_seq_ms, fib_par_ms);
    print_stats(pool.stats());

    std::cout << "\n[2] parallel_transform_reduce: Mandelbrot " << config.image_size << "x"
              << config.image_size << " (uneven rows)\n";
    const int size = config.image_size;
    const auto [m_seq, m_seq_ms] = timed([&] {
        std::uint64_t total = 0;
        for (int y = 0; y < size; ++y) total += mandelbrot_row(y, size);
        return total;
    });
    const auto [m_par, m_par_ms] = timed([&] {
        return workpool::parallel_transform_reduce(
            pool, 0, size, std::uint64_t{0}, std::plus<>{}, [size](int y) { return mandelbrot_row(y, size); }, 4);
    });
    if (m_seq != m_par) throw std::logic_error("mandelbrot results disagree");
    std::cout << "  total iterations " << m_par << '\n';
    report("mandelbrot", m_seq_ms, m_par_ms);

    std::cout << "\n[3] graceful shutdown (drain)\n";
    pool.shutdown(workpool::ShutdownMode::Drain);
    std::cout << "  accepting new work: " << std::boolalpha << pool.accepting() << '\n';
    try {
        pool.post([] {});
    } catch (const workpool::PoolStoppedError& e) {
        std::cout << "  post() after shutdown -> PoolStoppedError: " << e.what() << '\n';
    }
    std::cout << "\nfinal statistics\n";
    print_stats(pool.stats());
}

}  // namespace

int main(int argc, char** argv) {
    try {
        run(parse_args(argc, argv));
    } catch (const std::exception& e) {
        std::cerr << "error: " << e.what() << '\n';
        return EXIT_FAILURE;
    }
    return EXIT_SUCCESS;
}
