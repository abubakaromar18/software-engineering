"""Discovering migrations on disk.

Layout convention::

    migrations/
        0001_create_users.up.sql
        0001_create_users.down.sql      (optional: omit for irreversible)
        0002_add_posts.up.sql
        ...

The version is the integer prefix; zero-padding is cosmetic but keeps
directory listings sorted. Non-``.sql`` files (a README, say) are ignored, but
a ``.sql`` file that doesn't follow the convention is an error: a typo such as
``0003-add-index.up.sql`` should never be silently skipped.
"""

from __future__ import annotations

import re
from collections.abc import Iterable
from dataclasses import dataclass
from pathlib import Path

from schema_migrate.errors import MigrationLoadError
from schema_migrate.models import Migration
from schema_migrate.sqlscript import checksum

FILENAME_RE = re.compile(r"^(?P<version>\d+)_(?P<name>[a-z0-9][a-z0-9_]*)\.(?P<dir>up|down)\.sql$")
NAME_RE = re.compile(r"^[a-z0-9][a-z0-9_]*$")


@dataclass
class _Pair:
    name: str
    up: Path | None = None
    down: Path | None = None


def load_migrations(directory: Path) -> list[Migration]:
    """Load and validate every migration in ``directory``, sorted by version."""
    if not directory.is_dir():
        raise MigrationLoadError(f"migrations directory not found: {directory}")
    return build_migrations(p for p in directory.iterdir() if p.is_file())


def build_migrations(paths: Iterable[Path]) -> list[Migration]:
    pairs: dict[int, _Pair] = {}
    problems: list[str] = []

    for path in sorted(paths):
        if path.suffix != ".sql":
            continue
        match = FILENAME_RE.match(path.name)
        if not match:
            problems.append(f"{path.name}: expected NNNN_name.up.sql or NNNN_name.down.sql")
            continue
        version = int(match["version"])
        if version == 0:
            problems.append(f"{path.name}: version must be 1 or greater")
            continue
        pair = pairs.setdefault(version, _Pair(name=match["name"]))
        if pair.name != match["name"]:
            problems.append(f"{path.name}: version {version} is already used by '{pair.name}'")
            continue
        slot = match["dir"]
        if getattr(pair, slot) is not None:
            # Same version and name with different zero-padding, e.g. 1_x and 0001_x.
            problems.append(f"{path.name}: duplicate {slot} script for version {version}")
            continue
        setattr(pair, slot, path)

    for version, pair in pairs.items():
        if pair.up is None:
            problems.append(f"version {version} ({pair.name}) has a down script but no up script")

    if problems:
        raise MigrationLoadError("invalid migrations:\n  - " + "\n  - ".join(problems))

    migrations = []
    for version in sorted(pairs):
        pair = pairs[version]
        assert pair.up is not None
        up_sql = _read(pair.up)
        if not up_sql.strip():
            raise MigrationLoadError(f"{pair.up.name}: up script is empty")
        down_sql = _read(pair.down) if pair.down else None
        migrations.append(
            Migration(
                version=version,
                name=pair.name,
                up_sql=up_sql,
                down_sql=down_sql,
                checksum=checksum(up_sql),
            )
        )
    return migrations


def _read(path: Path) -> str:
    try:
        return path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as exc:
        raise MigrationLoadError(f"cannot read {path}: {exc}") from exc


def scaffold(directory: Path, name: str, existing: list[Migration]) -> tuple[Path, Path]:
    """Create an empty up/down pair numbered one past the highest version."""
    slug = re.sub(r"[^a-z0-9]+", "_", name.lower()).strip("_")
    if not NAME_RE.match(slug):
        raise MigrationLoadError(f"invalid migration name: {name!r}")
    version = max((m.version for m in existing), default=0) + 1
    directory.mkdir(parents=True, exist_ok=True)
    stem = f"{version:04d}_{slug}"
    up = directory / f"{stem}.up.sql"
    down = directory / f"{stem}.down.sql"
    up.write_text(f"-- {stem}: apply\n", encoding="utf-8")
    down.write_text(
        f"-- {stem}: revert (delete this file if the change is irreversible)\n", encoding="utf-8"
    )
    return up, down
