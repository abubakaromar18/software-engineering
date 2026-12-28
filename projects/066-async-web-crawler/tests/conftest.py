"""Run ``async def`` tests on a fresh event loop, without needing a pytest plugin.

Each coroutine test gets its own ``asyncio.run`` and a 10 s safety timeout, so
a deadlock fails one test instead of hanging the suite.
"""

import asyncio
import inspect

import pytest

TEST_TIMEOUT = 10.0


@pytest.hookimpl(tryfirst=True)
def pytest_pyfunc_call(pyfuncitem: pytest.Function) -> bool | None:
    if not inspect.iscoroutinefunction(pyfuncitem.obj):
        return None
    kwargs = {name: pyfuncitem.funcargs[name] for name in pyfuncitem._fixtureinfo.argnames}
    asyncio.run(asyncio.wait_for(pyfuncitem.obj(**kwargs), TEST_TIMEOUT))
    return True
