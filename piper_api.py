import re
import sys
from pathlib import Path

from piper import PiperVoice, SynthesisConfig
from pydantic import BaseModel

SAMPLE_WIDTH = 2  # bytes per sample (16-bit PCM)
CHANNELS = 1

# --- Punctuation pause map ---
PAUSE_MAP = {
    "?": 800,
    ".": 500,
    ",": 100,
    "...": 1000,
    "!": 700,
    ":": 400,
    ";": 400,
    "…": 1000,
    "-": 200,
    "—": 300,
    "(": 0,
    ")": 0,
    '"': 0,
    "'": 0,
}

# --- Synthesis config ---
SYN_CONFIG = SynthesisConfig(
    volume=1.0,
    length_scale=1.5,
    noise_scale=1.0,
    noise_w_scale=1.0,
    normalize_audio=False,
)


# --- Pydantic model for voice metadata ---
class AudioMeta(BaseModel):
    sample_rate: int
    quality: str


class VoiceMeta(BaseModel):
    audio: AudioMeta


def write_silence(ms: int, meta: VoiceMeta) -> None:
    """Write silence of given duration (ms) as raw PCM to stdout."""
    num_samples = int(meta.audio.sample_rate * ms / 1000)
    sys.stdout.buffer.write(b"\x00" * num_samples * SAMPLE_WIDTH)


def get_pause_ms(phrase: str) -> int:
    # longest patterns first (to catch "..." before ".")
    if phrase.endswith("...") or phrase.endswith("…"):
        return PAUSE_MAP["..."]
    last_char = phrase[-1]
    return PAUSE_MAP.get(last_char, 0)


# --- Args ---
import argparse

parser = argparse.ArgumentParser()
parser.add_argument("--voice", type=str, required=True)
args = parser.parse_args()

voice_path = Path("piper_models") / f"{args.voice}.onnx"
json_path = Path("piper_models") / f"{args.voice}.onnx.json"

# --- Load voice and metadata ---
voice = PiperVoice.load(str(voice_path))
with open(json_path, "r", encoding="utf-8") as f:
    meta = VoiceMeta.model_validate_json(f.read())

# --- Read text from stdin ---
TEXT = sys.stdin.read()

# --- Split text into phrases ---
phrases = re.findall(r".*?(?:\.\.\.|[.,!?]|\n|$)", TEXT, flags=re.DOTALL)
phrases = [p.strip() for p in phrases if p.strip()]

# --- Output raw PCM (no WAV) ---
# initial silence
write_silence(500, meta)

for phrase in phrases:
    # synthesize
    for chunk in voice.synthesize(phrase, SYN_CONFIG):
        sys.stdout.buffer.write(chunk.audio_int16_bytes)

    pause_ms = get_pause_ms(phrase)
    if pause_ms:
        write_silence(pause_ms, meta)
