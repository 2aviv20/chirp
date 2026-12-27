"""Print a redacted view of the Amsterdam boot result offline."""
from pathlib import Path
import quickjs


if __name__ == "__main__":
    path = Path(__file__).resolve().parents[2] / "network_har" / "amsterdam_2.boot.js"
    vm = quickjs.Context()
    vm.set_memory_limit(16 * 1024 * 1024)
    vm.set_time_limit(2)
    try:
        result = vm.eval(path.read_text(encoding="utf-8"))
        vm.set("bootResult", result)
        output = vm.eval("""
            JSON.stringify(bootResult.device())
        """)
    except quickjs.JSException as error:
        raise SystemExit(f"QuickJS failed: {str(error).splitlines()[0]}") from None
    print(output)
