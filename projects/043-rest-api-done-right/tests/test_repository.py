import threading

import pytest

from bookshelf.exceptions import BookNotFound, DuplicateIsbn, VersionConflict
from bookshelf.models import BookFields

FIELDS = BookFields(title="T", author="A", year=2000, genre="fiction", isbn="9780000000001")


def test_add_and_get(repository):
    record = repository.add(FIELDS)
    assert repository.get(record.id) == record
    assert record.version == 1
    assert record.created_at == record.updated_at


def test_get_missing_raises(repository):
    with pytest.raises(BookNotFound):
        repository.get("missing")


def test_isbn_must_be_unique(repository):
    repository.add(FIELDS)
    with pytest.raises(DuplicateIsbn):
        repository.add(FIELDS.model_copy(update={"title": "Other"}))


def test_replace_keeps_own_isbn_and_bumps_version(repository):
    record = repository.add(FIELDS)
    updated = repository.replace(
        record.id, FIELDS.model_copy(update={"title": "New"}), expected_version=1
    )
    assert updated.version == 2
    assert updated.fields.title == "New"
    assert updated.created_at == record.created_at
    assert updated.updated_at > record.updated_at


def test_replace_with_stale_version_is_rejected(repository):
    record = repository.add(FIELDS)
    repository.replace(record.id, FIELDS, expected_version=1)
    with pytest.raises(VersionConflict):
        repository.replace(record.id, FIELDS, expected_version=1)
    with pytest.raises(VersionConflict):
        repository.delete(record.id, expected_version=1)


def test_only_one_concurrent_writer_wins(repository):
    record = repository.add(FIELDS)
    outcomes: list[str] = []
    barrier = threading.Barrier(8)

    def writer(n: int) -> None:
        barrier.wait()
        try:
            repository.replace(
                record.id, FIELDS.model_copy(update={"title": f"w{n}"}), expected_version=1
            )
            outcomes.append("ok")
        except VersionConflict:
            outcomes.append("conflict")

    threads = [threading.Thread(target=writer, args=(n,)) for n in range(8)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    assert outcomes.count("ok") == 1
    assert outcomes.count("conflict") == 7
