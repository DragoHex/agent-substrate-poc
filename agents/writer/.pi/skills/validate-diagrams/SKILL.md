---
name: validate-diagrams
description: Validate mermaid diagram syntax and Excalidraw JSON structure in markdown output files. Checks for unquoted parentheses in node labels, reserved node IDs, non-ASCII characters, invalid Excalidraw JSON, and broken local image references.
---

Run the validator on the target markdown file:

```bash
source venv/bin/activate && python3 .pi/skills/validate-diagrams/validate_diagrams.py <file.md>
```

The validator checks three things:
- Mermaid syntax rules (unquoted parens, reserved node IDs, non-ASCII chars)
- Live mermaid.ink render test — actually renders each mermaid block to confirm validity
- All local `![...](path)` references point to files that exist on disk

## Fix Procedure

**Broken PNG refs** (`broken-img-refs > 0`):
- If you ran `generate_graph.py` this session and the file should exist: re-run the chart script.
- Otherwise: replace `![...](path.png)` with `<!-- AI-IMAGE: [detailed prompt] -->`.
- Never reference a local image path that does not exist on disk.

**Invalid mermaid** (HTTP 400 or syntax rule violations):
- Fix the syntax following `/skill:create-visualization` rules.
- Common fixes: quote labels with parentheses `A["text (parens)"]`, rename reserved node IDs (`end` → `endNode`), remove non-ASCII characters.

Re-run validation after each fix until the output shows `[OK]` with `0 broken-img-refs`.
