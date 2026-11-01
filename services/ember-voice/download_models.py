"""Download the three public Vietnamese NGHI/Piper voices; never accepts user-supplied URLs."""
import hashlib
import json
import urllib.parse
import urllib.request
from pathlib import Path

VOICES = {"ban-mai": "Ban Mai", "mai-phuong": "Mai Phương", "minh-khang": "Minh Khang"}
AGENT = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"


def main():
    root = Path("models")
    root.mkdir(exist_ok=True)
    hashes = {}
    for key, name in VOICES.items():
        for extension in (".onnx", ".onnx.json"):
            target = root / (key + extension)
            if not target.exists():
                request = urllib.request.Request("https://nghitts.app/api/model/" + urllib.parse.quote(name) + extension,
                    headers={"User-Agent": AGENT, "Referer": "https://nghitts.app/"})
                temporary = target.with_suffix(target.suffix + ".part")
                with urllib.request.urlopen(request, timeout=90) as response, temporary.open("wb") as output:
                    while block := response.read(1024 * 1024):
                        output.write(block)
                temporary.replace(target)
            hashes[target.name] = hashlib.sha256(target.read_bytes()).hexdigest()
            print(target.name, target.stat().st_size, flush=True)
    (root / "sha256.json").write_text(json.dumps(hashes, indent=2))


if __name__ == "__main__":
    main()
