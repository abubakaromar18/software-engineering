import asyncio

from crawler.throttle import HostThrottle


class FakeTime:
    """A clock that only moves when someone sleeps, so schedules are exact."""

    def __init__(self) -> None:
        self.now = 0.0

    def clock(self) -> float:
        return self.now

    async def sleep(self, seconds: float) -> None:
        self.now += seconds
        await asyncio.sleep(0)


async def test_requests_to_one_host_are_spaced_by_delay() -> None:
    t = FakeTime()
    throttle = HostThrottle(per_host=4, delay=2.0, clock=t.clock, sleep=t.sleep)
    starts: list[float] = []

    async def request() -> None:
        async with throttle.slot("a:80"):
            starts.append(t.clock())

    await asyncio.gather(*(request() for _ in range(4)))
    assert starts == [0.0, 2.0, 4.0, 6.0]


async def test_hosts_are_throttled_independently() -> None:
    t = FakeTime()
    throttle = HostThrottle(per_host=1, delay=5.0, clock=t.clock, sleep=t.sleep)
    starts: dict[str, float] = {}

    async def request(host: str) -> None:
        async with throttle.slot(host):
            starts[host] = t.clock()

    await asyncio.gather(request("a:80"), request("b:80"), request("c:80"))
    assert starts == {"a:80": 0.0, "b:80": 0.0, "c:80": 0.0}


async def test_per_host_concurrency_is_capped() -> None:
    throttle = HostThrottle(per_host=2, delay=0.0)
    in_flight = peak = 0

    async def request() -> None:
        nonlocal in_flight, peak
        async with throttle.slot("a:80"):
            in_flight += 1
            peak = max(peak, in_flight)
            await asyncio.sleep(0.01)
            in_flight -= 1

    await asyncio.gather(*(request() for _ in range(10)))
    assert peak == 2


async def test_crawl_delay_can_raise_but_never_lower_the_delay() -> None:
    throttle = HostThrottle(per_host=1, delay=1.0)
    throttle.set_min_delay("a:80", 0.5)
    assert throttle.delay_for("a:80") == 1.0
    throttle.set_min_delay("a:80", 3.0)
    assert throttle.delay_for("a:80") == 3.0
    assert throttle.delay_for("b:80") == 1.0


async def test_delay_raised_after_a_request_applies_to_the_next_one() -> None:
    # The robots.txt request itself goes through the throttle; the Crawl-delay
    # it reveals must still space the *following* request from it.
    t = FakeTime()
    throttle = HostThrottle(per_host=1, delay=0.0, clock=t.clock, sleep=t.sleep)
    async with throttle.slot("a:80"):
        pass
    throttle.set_min_delay("a:80", 3.0)
    async with throttle.slot("a:80"):
        assert t.clock() == 3.0
