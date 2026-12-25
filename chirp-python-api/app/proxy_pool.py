import time
from app.config import ProxyEntry


class ProxyPool:
    def __init__(self, proxies: list[ProxyEntry]) -> None:
        self._proxies = proxies
        self._idx = 0
        self._cooldown_until: dict[str, float] = {}

    def has_proxies(self) -> bool:
        return len(self._proxies) > 0

    def next_proxy(self) -> ProxyEntry | None:
        if not self._proxies:
            return None
        now = time.monotonic()
        total = len(self._proxies)
        for _ in range(total):
            entry = self._proxies[self._idx % total]
            self._idx += 1
            if self._cooldown_until.get(entry.url, 0.0) <= now:
                return entry
        return self._proxies[0]

    def penalize(self, entry: ProxyEntry | None, seconds: float = 30.0) -> None:
        if entry is None:
            return
        self._cooldown_until[entry.url] = time.monotonic() + seconds