#!/usr/bin/env python3
"""Minimal Pi Writer Agent using vendored blogger .pi/skills and AGENTS.md.

Reads the multi-file Markdown research package in --source-dir, prepares a
consolidated input bundle at output/extracted-source.md (expected by
generate-teaching-article), and drives `pi --mode rpc` with /skill commands.
"""

from __future__ import annotations

import argparse
import json
import os
import subprocess
from pathlib import Path


def build_extracted_source(source_dir: Path, out_dir: Path) -> Path:
    """Concatenate research-package/*.md into output/extracted-source.md."""
    out_dir.mkdir(parents=True, exist_ok=True)
    md_files = sorted(source_dir.glob("*.md"))
    if not md_files:
        raise FileNotFoundError(f"No .md files found in {source_dir}")
    parts = []
    for p in md_files:
        parts.append(f"<!-- SOURCE: {p.name} -->\n{p.read_text(encoding='utf-8').strip()}")
    target = out_dir / "extracted-source.md"
    target.write_text("\n\n---\n\n".join(parts) + "\n", encoding="utf-8")
    return target


def parse_rpc_delta(line: str) -> tuple[str | None, bool]:
    """Parse one JSONL event from `pi --mode rpc`."""
    try:
        ev = json.loads(line)
    except json.JSONDecodeError:
        return None, False
    if ev.get("type") == "message_update":
        delta = ev.get("assistantMessageEvent", {})
        if delta.get("type") == "text_delta":
            return delta.get("delta", ""), False
    if ev.get("type") == "agent_end":
        return None, True
    return None, False


def ensure_openrouter_models_json(model_id: str) -> None:
    """Register custom/latest OpenRouter models in ~/.pi/agent/models.json."""
    cfg_dir = Path.home() / ".pi" / "agent"
    cfg_dir.mkdir(parents=True, exist_ok=True)
    cfg = {
        "providers": {
            "openrouter": {
                "baseUrl": "https://openrouter.ai/api/v1",
                "api": "openai-completions",
                "apiKey": "OPENROUTER_API_KEY",
                "models": [
                    {"id": model_id},
                    {"id": "nvidia/nemotron-3.5-lightning:free"},
                    {"id": "google/gemma-4-31b-it:free"},
                    {"id": "z-ai/glm-4.5-air:free"},
                ],
            }
        }
    }
    (cfg_dir / "models.json").write_text(json.dumps(cfg, indent=2), encoding="utf-8")


def run_pi_rpc(
    prompt: str,
    cwd: Path,
    provider: str,
    model: str,
    thinking: str,
) -> str:
    """Run pi in headless RPC mode inside cwd (where .pi/skills + AGENTS.md live)."""
    if provider == "openrouter":
        ensure_openrouter_models_json(model)
    proc = subprocess.Popen(
        [
            "pi",
            "--mode",
            "rpc",
            "--provider",
            provider,
            "--model",
            model,
            "--thinking",
            thinking,
            "--no-session",
        ],
        cwd=str(cwd),
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        text=True,
    )
    assert proc.stdin and proc.stdout
    proc.stdin.write(json.dumps({"type": "prompt", "message": prompt}) + "\n")
    proc.stdin.flush()

    chunks: list[str] = []
    errors: list[str] = []
    for line in proc.stdout:
        raw_line = line.strip()
        if not raw_line:
            continue
        text, done = parse_rpc_delta(raw_line)
        if text:
            chunks.append(text)
        if '"error"' in raw_line:
            errors.append(raw_line)
            print(f"[pi-rpc] {raw_line}", flush=True)
        if done:
            break
    proc.stdin.close()
    proc.terminate()
    try:
        proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill()
    result = "".join(chunks)
    if not result.strip() and errors:
        raise RuntimeError(f"pi rpc failed without output: {errors[-1]}")
    return result


def main() -> None:
    parser = argparse.ArgumentParser(description="Pi Writer Agent (.pi/skills)")
    parser.add_argument(
        "--source-dir",
        default="/workspace/research-package",
        help="Directory containing ADK research package Markdown files",
    )
    parser.add_argument(
        "--out-dir",
        default="/workspace/output",
        help="Output directory for generated articles",
    )
    parser.add_argument(
        "--workdir",
        default="/workspace",
        help="Working directory containing .pi/skills and AGENTS.md",
    )
    parser.add_argument(
        "--skill",
        default="generate-teaching-article",
        help="Skill name under .pi/skills to run",
    )
    parser.add_argument(
        "--provider",
        default=os.environ.get("PI_PROVIDER", "openrouter"),
    )
    parser.add_argument(
        "--model",
        default=os.environ.get("PI_MODEL", "nvidia/nemotron-3.5-lightning:free"),
    )
    parser.add_argument(
        "--thinking",
        default=os.environ.get("PI_THINKING", "off"),
    )
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Write deterministic offline article without calling LLM",
    )
    args = parser.parse_args()

    out_dir = Path(args.out_dir)
    extracted = build_extracted_source(Path(args.source_dir), out_dir)
    print(f"[writer] prepared {extracted} ({extracted.stat().st_size} bytes)")

    article_path = out_dir / "teaching-article.md"
    if args.dry_run:
        article_path.write_text(
            f"# Distilled Teaching Article\n\nGenerated in dry-run from `{extracted.name}` using `/skill:{args.skill}`.\n",
            encoding="utf-8",
        )
        print(f"[writer] dry-run wrote {article_path}")
        return

    prompt = (
        f"/skill:{args.skill} Read {extracted} and write the article to {article_path}."
    )
    out_text = run_pi_rpc(
        prompt, Path(args.workdir), args.provider, args.model, args.thinking
    )
    if not article_path.exists():
        if out_text.strip():
            article_path.write_text(out_text.strip() + "\n", encoding="utf-8")
        else:
            raise RuntimeError(
                f"Writer produced no output at {article_path}; check pi-rpc / OpenRouter API key logs"
            )
    print(f"[writer] finished {article_path} ({article_path.stat().st_size} bytes)")


if __name__ == "__main__":
    main()
