"""Dynamic Programming Workbench.

Classic DP problems implemented in several styles (top-down memoization,
bottom-up tabulation, and space- or time-optimised variants) so they can be
cross-checked for correctness and timed side by side.
"""

from dpbench.registry import PROBLEMS, Problem, get_problem

__all__ = ["PROBLEMS", "Problem", "get_problem"]
__version__ = "1.0.0"
