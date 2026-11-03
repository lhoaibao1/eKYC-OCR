"""Ember's private Vietnamese voice service. No recordings or answer text are written to disk.

Piper inference runs on the separate voice VPS; HUB proxies authenticated speech requests over pinned TLS.
Models are from the NGHI-TTS project (https://github.com/nghimestudio/nghitts).
"""
import argparse
import asyncio
import hmac
import io
import json
import os
import re
import ssl
import threading
import time
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

GREETING = "Ember đây! Anh hoặc chị cần Ember giúp gì ạ?"
CATALOG = Path(__file__).with_name("voices.json")
if not CATALOG.exists():
    CATALOG = Path(__file__).resolve().parents[2] / "backend/server/ember_voices.json"
VOICES = json.loads(CATALOG.read_text())

WORDS = ["không", "một", "hai", "ba", "bốn", "năm", "sáu", "bảy", "tám", "chín"]


def number_vi(number):
    number = int(number)
    if number == 0:
        return WORDS[0]
    if number < 0:
        return "âm " + number_vi(-number)
    groups = []
    while number:
        groups.append(number % 1000)
        number //= 1000
    units = ["", "nghìn", "triệu", "tỷ", "nghìn tỷ", "triệu tỷ"]
    out = []
    for i in range(len(groups) - 1, -1, -1):
        n = groups[i]
        if not n:
            continue
        hundred, rest = divmod(n, 100)
        tens, one = divmod(rest, 10)
        part = []
        if hundred or (out and rest):
            part += [WORDS[hundred], "trăm"]
        if tens > 1:
            part += [WORDS[tens], "mươi"]
        elif tens == 1:
            part.append("mười")
        elif one and part:
            part.append("lẻ")
        if one:
            part.append("mốt" if one == 1 and tens > 1 else "lăm" if one == 5 and tens else WORDS[one])
        if i < len(units) and units[i]:
            part.append(units[i])
        out.extend(part)
    return " ".join(out)


def clean_text(text):
    text = re.sub(r"\bEmber\b", "Em bơ", str(text), flags=re.I)
    text = re.sub(r"https?://\S+", "", text)
    text = re.sub(r"<[^>]*>", " ", text)
    text = re.sub(r"[*#`]+", "", text)

    def money(match):
        raw = match.group(1).replace(".", "").replace(",", ".")
        try:
            return number_vi(int(float(raw))) + " đồng"
        except (ValueError, OverflowError):
            return match.group(0)

    text = re.sub(r"(\d[\d.,]*)\s*(?:VND\b|đồng\b|đ\b|₫)", money, text, flags=re.I)
    text = re.sub(r"\b(\d{1,2})/(\d{1,2})/(\d{4})\b", lambda m: "ngày " + number_vi(m[1]) + " tháng " + number_vi(m[2]) + " năm " + number_vi(m[3]), text)
    text = re.sub(r"\b(\d{1,3}(?:\.\d{3})+)\b", lambda m: number_vi(m[0].replace(".", "")), text)
    text = re.sub(r"(\d+)(?:[,.](\d+))?\s*%", lambda m: number_vi(m[1]) + (" phẩy " + " ".join(WORDS[int(x)] for x in m[2]) if m[2] else "") + " phần trăm", text)
    return re.sub(r"\s+", " ", text).strip()


class VoicePool:
    """Three fixed small voices, warmed once. Inference stays serialized on the two-core VPS."""
    def __init__(self, root):
        self.root = Path(root)
        self.lock = threading.Lock()
        self.voices = {}

    def render(self, text, voice_id="ember", speed=1.0):
        from piper import PiperVoice, SynthesisConfig
        selected = VOICES[voice_id]
        with self.lock:
            if selected["model"] not in self.voices:
                self.voices[selected["model"]] = PiperVoice.load(str(self.root / (selected["model"] + ".onnx")))
            voice = self.voices[selected["model"]]
            output = io.BytesIO()
            config = SynthesisConfig(length_scale=selected["length"] / speed, noise_scale=0.55, noise_w_scale=0.7)
            with wave.open(output, "wb") as wav:
                voice.synthesize_wav(clean_text(text), wav, syn_config=config)
            return output.getvalue()


class SpeechService:
    def __init__(self, models):
        self.local = VoicePool(models)
        self.greetings = {}
        self.cache_lock = threading.Lock()

    async def online(self, text, voice, speed):
        import edge_tts
        rate = f"{round((speed - 1) * 100):+d}%"
        pitch = f"{voice.get('pitch', 0):+d}Hz"
        audio = bytearray()
        talk = edge_tts.Communicate(clean_text(text), voice["voice"], rate=rate, pitch=pitch,
                                   connect_timeout=6, receive_timeout=12)
        async for chunk in talk.stream():
            if chunk["type"] == "audio":
                audio.extend(chunk["data"])
                if len(audio) > 4 * 1024 * 1024:
                    raise ValueError("audio too large")
        if not audio:
            raise ValueError("empty audio")
        return bytes(audio)

    def render(self, text, voice_id="hoaimy", speed=1.0):
        voice = VOICES[voice_id]
        key = (voice_id, round(speed, 2)) if text == GREETING else None
        if key:
            with self.cache_lock:
                if key in self.greetings:
                    return self.greetings[key]
        fallback = False
        if voice["engine"] == "edge":
            try:
                audio = asyncio.run(asyncio.wait_for(self.online(text, voice, speed), timeout=18))
                content_type = "audio/mpeg"
            except Exception as error:
                print(json.dumps({"event": "online_voice_fallback", "voice": voice_id, "type": type(error).__name__}), flush=True)
                audio = self.local.render(text, voice["fallback"], speed)
                content_type, fallback = "audio/wav", True
        else:
            audio = self.local.render(text, voice_id, speed)
            content_type = "audio/wav"
        result = (audio, content_type, fallback)
        if key and not fallback:
            with self.cache_lock:
                if len(self.greetings) >= 128:
                    self.greetings.pop(next(iter(self.greetings)))
                self.greetings[key] = result
        return result


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        pass  # Request text, authorization and URL query strings never go to logs.

    def reply(self, status, body, content_type="application/json", fallback=False):
        if not isinstance(body, bytes):
            body = json.dumps(body, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        if fallback:
            self.send_header("X-Ember-Voice-Fallback", "1")
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.end_headers()
        self.wfile.write(body)

    def authorized(self):
        return hmac.compare_digest(self.headers.get("Authorization", ""), "Bearer " + self.server.token)

    def do_GET(self):
        if not self.authorized():
            return self.reply(401, {"error": "unauthorized"})
        if self.path == "/healthz":
            return self.reply(200, {"ok": True, "service": "ember-voice", "voices": len(VOICES)})
        if self.path == "/v1/voices":
            return self.reply(200, {"voices": [{"id": k, "name": v["name"], "kind": v["kind"]} for k, v in VOICES.items()]})
        return self.reply(404, {"error": "not_found"})

    def do_POST(self):
        if not self.authorized():
            self.close_connection = True
            return self.reply(401, {"error": "unauthorized"})
        if self.path != "/v1/speech":
            return self.reply(404, {"error": "not_found"})
        try:
            size = int(self.headers.get("Content-Length", "0"))
            if size <= 0 or size > 16000:
                self.close_connection = True
                return self.reply(413, {"error": "too_large"})
            body = json.loads(self.rfile.read(size))
            if not isinstance(body, dict):
                return self.reply(400, {"error": "invalid_json"})
            text, voice = str(body.get("text", "")).strip(), body.get("voice", "hoaimy")
            speed = float(body.get("speed", 1.0))
            if not text or len(text) > 1200 or voice not in VOICES or not 0.7 <= speed <= 1.5:
                return self.reply(400, {"error": "invalid_speech_request"})
            if not self.server.slots.acquire(blocking=False):
                return self.reply(429, {"error": "busy"})
            started = time.monotonic()
            try:
                audio, content_type, fallback = self.server.pool.render(text, voice, speed)
                self.reply(200, audio, content_type, fallback)
                print(json.dumps({"event": "speech", "voice": voice, "ms": round((time.monotonic() - started) * 1000), "bytes": len(audio)}), flush=True)
            finally:
                self.server.slots.release()
        except (ValueError, TypeError, json.JSONDecodeError):
            self.reply(400, {"error": "invalid_json"})
        except (BrokenPipeError, ConnectionResetError):
            pass
        except Exception as error:
            print(json.dumps({"event": "speech_error", "type": type(error).__name__}), flush=True)
            self.reply(503, {"error": "voice_unavailable"})


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--models", default="models")
    parser.add_argument("--port", type=int, default=30443)
    parser.add_argument("--token", default="/etc/ember-voice/token")
    parser.add_argument("--cert", default="/etc/ember-voice/server.crt")
    parser.add_argument("--key", default="/etc/ember-voice/server.key")
    parser.add_argument("--greetings", help="Render the three fixed greetings and exit")
    args = parser.parse_args()
    pool = SpeechService(args.models)
    if args.greetings:
        directory = Path(args.greetings)
        directory.mkdir(parents=True, exist_ok=True)
        for voice, config in VOICES.items():
            audio, content_type, fallback = pool.render(GREETING, voice)
            if fallback:
                raise RuntimeError("Greeting needs its real selected voice: " + voice)
            extension = ".mp3" if content_type == "audio/mpeg" else ".wav"
            (directory / (voice + extension)).write_bytes(audio)
            print(json.dumps({"voice": voice, "bytes": len(audio)}), flush=True)
        return
    for voice_id, config in VOICES.items():
        if config["engine"] == "piper":
            pool.local.render("Ember đã sẵn sàng.", voice_id)
    # Fixed greetings are public and pre-rendered; ordinary answers are never cached or stored.
    for voice_id, config in VOICES.items():
        extension = ".mp3" if config["engine"] == "edge" else ".wav"
        greeting_file = Path(args.models).parent / "greetings" / (voice_id + extension)
        if greeting_file.exists():
            pool.greetings[(voice_id, 1.0)] = (greeting_file.read_bytes(), "audio/mpeg" if extension == ".mp3" else "audio/wav", False)
    server = ThreadingHTTPServer(("0.0.0.0", args.port), Handler)
    server.daemon_threads = True
    server.pool = pool
    server.token = Path(args.token).read_text().strip()
    server.slots = threading.BoundedSemaphore(2)
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.minimum_version = ssl.TLSVersion.TLSv1_2
    tls.load_cert_chain(args.cert, args.key)
    server.socket = tls.wrap_socket(server.socket, server_side=True)
    print(json.dumps({"event": "ready", "port": args.port}), flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
