from dataclasses import dataclass
import os

from dotenv import load_dotenv


load_dotenv()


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
    debug: bool
    proxy_state_file: str
    device_file: str = ""


def load_settings() -> Settings:
    key = os.environ.get("TESTER_KEY", "").strip()
    if not key:
        raise RuntimeError("Missing required environment variable: TESTER_KEY")

    base_url = os.environ.get("CHIRP_BASE_URL", "https://chirp.clerix.io").rstrip("/")
    raw_proxies = os.environ.get("CHIRP_PROXIES", "")
    # Accept real multiline .env values as well as literal ``\n`` or semicolon
    # separators, which are easier to enter in some Windows editors.
    raw_proxies = raw_proxies.replace("\\n", "\n").replace(";", "\n")
    debug = os.environ.get("CHIRP_DEBUG", "0").lower() in {"1", "true", "yes", "on"}
    proxy_state_file = os.environ.get(
        "CHIRP_PROXY_STATE_FILE",
        os.path.join(os.path.dirname(os.path.dirname(__file__)), ".proxy_state"),
    )

    proxies: list[ProxyEntry] = []
    for line in raw_proxies.splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        host, port, user, pwd = line.split(":", 3)
        proxies.append(ProxyEntry(host=host, port=int(port), username=user, password=pwd))

    return Settings(
        tester_key=key,
        base_url=base_url,
        proxies=proxies,
        debug=debug,
        proxy_state_file=proxy_state_file,
        device_file=os.environ.get("CHIRP_DEVICE_FILE", ""),
    )
