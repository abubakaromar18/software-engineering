import pytest

from bookshelf.config import ConfigError, Settings


def test_defaults_from_empty_env():
    assert Settings.from_env({}) == Settings()


def test_reads_environment():
    settings = Settings.from_env(
        {
            "BOOKSHELF_DEFAULT_PAGE_SIZE": "10",
            "BOOKSHELF_MAX_PAGE_SIZE": "25",
            "BOOKSHELF_REQUIRE_IF_MATCH": "false",
            "BOOKSHELF_SEED_DEMO_DATA": "yes",
            "BOOKSHELF_PORT": "9000",
        }
    )
    assert settings.default_page_size == 10
    assert settings.max_page_size == 25
    assert settings.require_if_match is False
    assert settings.seed_demo_data is True
    assert settings.port == 9000


@pytest.mark.parametrize(
    "env",
    [
        {"BOOKSHELF_PORT": "eighty"},
        {"BOOKSHELF_REQUIRE_IF_MATCH": "maybe"},
        {"BOOKSHELF_DEFAULT_PAGE_SIZE": "0"},
        {"BOOKSHELF_DEFAULT_PAGE_SIZE": "50", "BOOKSHELF_MAX_PAGE_SIZE": "10"},
        {"BOOKSHELF_PROBLEM_BASE_URI": "https://x.example/problems"},
    ],
)
def test_invalid_values_fail_fast(env):
    with pytest.raises(ConfigError):
        Settings.from_env(env)
