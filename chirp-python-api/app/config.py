from dataclasses import dataclass
import os


@dataclass(frozen=True)
class ProxyEntry:
    host: str
    port: int
    username: str
    password: str

    @property
    def url(self) -> str:
        return f"http://{self.username}:{self.password}@{self.host}:{self.port}"


@dataclass(frozen=True)
class Settings:
    tester_key: str
    base_url: str
    proxies: list[ProxyEntry]


def load_settings() -> Settings:
    key = os.environ.get("TESTER_KEY", "").strip()
    if not key:
        raise RuntimeError("Missing required environment variable: TESTER_KEY")

    base_url = os.environ.get("CHIRP_BASE_URL", "https://chirp.clerix.io").rstrip("/")
    raw_proxies = os.environ.get("CHIRP_PROXIES", "")

    proxies: list[ProxyEntry] = []
    for line in raw_proxies.splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        host, port, user, pwd = line.split(":", 3)
        proxies.append(ProxyEntry(host=host, port=int(port), username=user, password=pwd))

    return Settings(tester_key=key, base_url=base_url, proxies=proxies)