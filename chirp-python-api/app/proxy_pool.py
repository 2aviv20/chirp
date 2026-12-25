import time
from pathlib import Path
from app.config import ProxyEntry


class ProxyPool:
    def __init__(self, proxies: list[ProxyEntry], state_file: str | None = None) -> None:
        self._proxies = proxies
        self._state_file = Path(state_file) if state_file else None
        self._idx = self._load_index()
        self._cooldown_until: dict[str, float] = {}

    def _load_index(self) -> int:
        if not self._state_file or not self._state_file.exists() or not self._proxies:
            return 0
        try:
            return int(self._state_file.read_text(encoding="utf-8").strip()) % len(self._proxies)
        except (OSError, ValueError):
            return 0

    def _save_index(self) -> None:
        if not self._state_file:
            return
        try:
            self._state_file.parent.mkdir(parents=True, exist_ok=True)
            self._state_file.write_text(str(self._idx), encoding="utf-8")
        except OSError:
            # Proxy persistence is an optimization; failure must not stop traffic.
            return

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
            self._save_index()
            if self._cooldown_until.get(entry.url, 0.0) <= now:
                return entry
        # Everything is cooling down: use the proxy that recovers first.
        return min(self._proxies, key=lambda entry: self._cooldown_until[entry.url])

    def penalize(self, entry: ProxyEntry | None, seconds: float = 30.0) -> None:
        if entry is None:
            return
        self._cooldown_until[entry.url] = time.monotonic() + seconds
