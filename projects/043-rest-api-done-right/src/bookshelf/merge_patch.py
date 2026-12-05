"""JSON Merge Patch (RFC 7396).

A merge patch is a partial document: present keys overwrite, ``null`` deletes,
nested objects merge recursively, and anything else (including arrays)
replaces the target value wholesale.
"""

from __future__ import annotations

import copy
from typing import Any


def apply_merge_patch(target: Any, patch: Any) -> Any:
    """Return a new document with ``patch`` applied to ``target``.

    Neither argument is mutated.
    """
    if not isinstance(patch, dict):
        return copy.deepcopy(patch)

    result: dict[str, Any] = copy.deepcopy(target) if isinstance(target, dict) else {}
    for key, value in patch.items():
        if value is None:
            result.pop(key, None)
        else:
            result[key] = apply_merge_patch(result.get(key), value)
    return result
