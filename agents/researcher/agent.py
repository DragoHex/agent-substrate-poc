#!/usr/bin/env python3
"""Minimal ADK Research Agent using OpenRouter (via LiteLLM) + web_search/fetch_url.

Given --topic and --prompt, searches the web, reads primary pages, and writes a
concise, no-fluff multi-file Markdown source package under --out.
"""

from __future__ import annotations

import argparse
import asyncio
import html
import os
import re
import urllib.parse
import urllib.request
from pathlib import Path

FILE_BLOCK_RE = re.compile(
    r"=== FILE:\s*([A-Za-z0-9._-]+)\s*===\n(.*?)(?=\n=== FILE:|\Z)",
    re.DOTALL,
)
TAG_RE = re.compile(r"<[^>]+>")
RESULT_LINK_RE = re.compile(
    r'<a[^>]+class="result__a"[^>]+href="([^"]+)"[^>]*>(.*?)</a>', re.DOTALL
)

SYSTEM_INSTRUCTION = """You are a concise technical research compiler.
Use web_search and fetch_url to gather primary sources, specs, benchmarks, and docs.
Produce a zero-fluff, high-signal Markdown source package split into EXACTLY four files.
Emit ONLY file blocks using this exact delimiter format:

=== FILE: 00-index.md ===
(Title, 3-sentence thesis, key takeaways bullets, reading order)

=== FILE: 01-core-concepts.md ===
(Definitions, architecture mechanics, core trade-offs — bullets and tables only)

=== FILE: 02-evidence-and-benchmarks.md ===
(Concrete numbers, latency/cost/scale figures, failure modes, real-world examples)

=== FILE: 03-sources.md ===
(Numbered list of verified URLs and 1-line summary of what each source establishes)

Rules: No filler, no intro/outro chatter, every claim tied to retrieved sources."""


def web_search(query: str, max_results: int = 5) -> str:
    """Search the web via DuckDuckGo HTML lite and return titles + URLs."""
    url = "https://html.duckduckgo.com/html/?q=" + urllib.parse.quote_plus(query)
    req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
    try:
        with urllib.request.urlopen(req, timeout=10) as resp:
            body = resp.read().decode("utf-8", errors="ignore")
    except Exception as exc:
        return f"search error: {exc}"

    hits = []
    for href, raw_title in RESULT_LINK_RE.findall(body):
        title = html.unescape(TAG_RE.sub("", raw_title)).strip()
        parsed = urllib.parse.urlparse(href)
        qs = urllib.parse.parse_qs(parsed.query)
        real_url = qs.get("uddg", [href])[0]
        hits.append(f"- {title}: {real_url}")
        if len(hits) >= max_results:
            break
    return "\n".join(hits) if hits else "No results found."


def fetch_url(url: str, max_chars: int = 6000) -> str:
    """Fetch a webpage and return plain text truncated to max_chars."""
    req = urllib.request.Request(url, headers={"User-Agent": "Mozilla/5.0"})
    try:
        with urllib.request.urlopen(req, timeout=10) as resp:
            raw = resp.read().decode("utf-8", errors="ignore")
    except Exception as exc:
        return f"fetch error: {exc}"
    text = re.sub(r"\s+", " ", html.unescape(TAG_RE.sub(" ", raw))).strip()
    return text[:max_chars]


def write_source_package(raw_text: str, out_dir: Path, topic: str) -> list[Path]:
    """Parse === FILE: name === blocks into out_dir, with single-file fallback."""
    out_dir.mkdir(parents=True, exist_ok=True)
    matches = FILE_BLOCK_RE.findall(raw_text)
    written: list[Path] = []
    if matches:
        for fname, body in matches:
            safe = Path(fname).name
            p = out_dir / safe
            p.write_text(body.strip() + "\n", encoding="utf-8")
            written.append(p)
        return written

    p = out_dir / "00-index.md"
    p.write_text(f"# Research Package: {topic}\n\n{raw_text.strip()}\n", encoding="utf-8")
    return [p]


def dry_run_package(topic: str, prompt: str) -> str:
    """Deterministic multi-file Markdown fixture for offline smoke tests."""
    return f"""=== FILE: 00-index.md ===
# {topic}

Thesis: Distilled source package for "{topic}" ({prompt}).
- Core focus: architecture boundaries, state lifecycle, security invariants.
- Downstream target: teaching article distillation via Pi writer agent.

=== FILE: 01-core-concepts.md ===
# Core Concepts

- **Control vs Data Plane:** Separate placement/identity from untrusted execution.
- **Sandbox Isolation:** Enforce kernel/network boundaries outside workload code.
- **State Hibernation:** Externalize workspace state to reclaim idle compute.

=== FILE: 02-evidence-and-benchmarks.md ===
# Evidence & Trade-offs

| Metric | Target | Mechanism |
| :--- | :--- | :--- |
| Wake Latency | <500 ms | Warm pool + snapshot restore |
| Secret Exposure | Zero in sandbox | Egress MITM header swap |

=== FILE: 03-sources.md ===
# Sources

1. Primary Architecture Spec — Stateful AI Agent Platform reference.
2. Prompt Context — {prompt}
"""


async def run_adk(topic: str, prompt: str, model: str) -> str:
    """Execute ADK LlmAgent backed by OpenRouter (LiteLLM) + web_search/fetch_url."""
    from google.adk.agents import LlmAgent
    from google.adk.models.lite_llm import LiteLlm
    from google.adk.runners import Runner
    from google.adk.sessions import InMemorySessionService
    from google.genai import types

    adk_model = (
        model.removeprefix("gemini/")
        if model.startswith(("gemini/", "gemini-"))
        else LiteLlm(model=model)
    )
    agent = LlmAgent(
        name="research_compiler",
        model=adk_model,
        description="Compiles concise multi-file Markdown research packages.",
        instruction=SYSTEM_INSTRUCTION,
        tools=[web_search, fetch_url],
    )
    session_service = InMemorySessionService()
    session = await session_service.create_session(
        app_name="ate-researcher", user_id="ax-task"
    )
    runner = Runner(
        agent=agent, app_name="ate-researcher", session_service=session_service
    )
    user_msg = types.Content(
        role="user",
        parts=[types.Part(text=f"Topic: {topic}\nPrompt: {prompt}")],
    )
    chunks: list[str] = []
    async for event in runner.run_async(
        user_id="ax-task", session_id=session.id, new_message=user_msg
    ):
        if event.is_final_response() and event.content and event.content.parts:
            for part in event.content.parts:
                if getattr(part, "text", None):
                    chunks.append(part.text)
    return "\n".join(chunks)


def main() -> None:
    parser = argparse.ArgumentParser(description="ADK Research Source Package Agent")
    parser.add_argument("--topic", required=True, help="Research topic")
    parser.add_argument("--prompt", required=True, help="Research scope/prompt")
    parser.add_argument(
        "--out",
        default="/workspace/research-package",
        help="Output directory for Markdown source files",
    )
    parser.add_argument(
        "--model",
        default=os.environ.get("ADK_MODEL", "openrouter/nvidia/nemotron-3.5-lightning:free"),
        help="LiteLLM/OpenRouter model name",
    )
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Emit deterministic offline package without calling LLM",
    )
    args = parser.parse_args()

    raw = (
        dry_run_package(args.topic, args.prompt)
        if args.dry_run
        else asyncio.run(run_adk(args.topic, args.prompt, args.model))
    )
    files = write_source_package(raw, Path(args.out), args.topic)
    for f in files:
        print(f"[researcher] wrote {f} ({f.stat().st_size} bytes)")


if __name__ == "__main__":
    main()
