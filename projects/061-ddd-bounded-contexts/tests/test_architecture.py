"""Fitness functions: the context map is enforced by tests, not by goodwill.

Each module's imports are read with ``ast`` (nothing is executed) and checked
against the dependency rules of the architecture.
"""

from __future__ import annotations

import ast
from pathlib import Path

import pytest

PACKAGE_ROOT = Path(__file__).resolve().parents[1] / "src" / "ddd_contexts"


def module_name(path: Path) -> str:
    parts = path.relative_to(PACKAGE_ROOT.parent).with_suffix("").parts
    return ".".join(parts[:-1] if parts[-1] == "__init__" else parts)


def imports_of(path: Path) -> set[str]:
    tree = ast.parse(path.read_text(), filename=str(path))
    package = module_name(path) if path.name == "__init__.py" else module_name(path).rpartition(".")[0]
    found: set[str] = set()
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            found.update(alias.name for alias in node.names)
        elif isinstance(node, ast.ImportFrom):
            if node.level:
                base = package.rsplit(".", node.level - 1)[0] if node.level > 1 else package
                found.add(f"{base}.{node.module}" if node.module else base)
            elif node.module:
                found.add(node.module)
    return found


def modules_under(subpackage: str) -> list[Path]:
    return sorted((PACKAGE_ROOT / subpackage.replace(".", "/")).rglob("*.py"))


def internal(imports: set[str]) -> set[str]:
    return {name for name in imports if name.startswith("ddd_contexts")}


def test_package_is_discovered() -> None:
    assert len(modules_under("ordering")) > 5 and len(modules_under("shipping")) > 5


@pytest.mark.parametrize(("context", "other"), [("ordering", "shipping"), ("shipping", "ordering")])
def test_contexts_never_import_each_other(context: str, other: str) -> None:
    offenders = {
        module_name(path): sorted(i for i in internal(imports_of(path)) if i.startswith(f"ddd_contexts.{other}"))
        for path in modules_under(context)
    }
    assert {m: v for m, v in offenders.items() if v} == {}


@pytest.mark.parametrize("context", ["ordering", "shipping"])
def test_domain_layer_is_pure(context: str) -> None:
    """Domain code may use only the shared kernel and its own domain package."""
    allowed = ("ddd_contexts.shared_kernel", f"ddd_contexts.{context}.domain")
    offenders = {
        module_name(path): sorted(i for i in internal(imports_of(path)) if not i.startswith(allowed))
        for path in modules_under(f"{context}.domain")
    }
    assert {m: v for m, v in offenders.items() if v} == {}


@pytest.mark.parametrize("context", ["ordering", "shipping"])
def test_only_composition_root_touches_external_systems(context: str) -> None:
    for path in modules_under(context):
        assert not any(i.startswith("ddd_contexts.external") for i in imports_of(path)), module_name(path)


def test_shared_kernel_depends_on_nothing() -> None:
    for path in modules_under("shared_kernel"):
        assert internal(imports_of(path)) <= {"ddd_contexts.shared_kernel.domain"}, module_name(path)


def test_platform_has_no_business_vocabulary() -> None:
    for path in modules_under("platform"):
        assert not any(i.startswith(("ddd_contexts.ordering", "ddd_contexts.shipping")) for i in imports_of(path))
