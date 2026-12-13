---
name: review-article
description: Review a generated article (teaching, substack, or linkedin) for factual accuracy, technical correctness, style-rule violations, and structural completeness. Classifies each issue as Critical, High, Medium, or Low and emits a machine-readable REVIEW_VERDICT line.
---

Review the specified article and save a structured review report.

## Step 1: Read the Article

Read the article file provided in the prompt (e.g. `output/teaching-article.md`,
`output/substack-article.md`, or `output/linkedin-post.md`). Read it completely.
Note the article type (teaching / substack / linkedin) as stated in the prompt.

## Step 2: Apply Review Criteria

Check every criterion below. Collect issues as you read.

### Universal Style Rules (applies to ALL article types)

These are hard constraints from the system prompt. Any violation is at least a Medium issue.

| Violation | Severity |
|---|---|
| Semicolons (`;`) present | High |
| Em-dashes (`—`) present | High |
| Banned words present: `delve`, `tapestry`, `testament`, `beacon`, `in conclusion`, `it is important to note`, `furthermore`, `moreover`, `navigating the complexities`, `landscape` | High |
| Passive voice used frequently (more than 2 instances per section) | Medium |
| Sentence length uniform throughout (no burstiness) — all sentences similar length | Medium |
| Introductory filler present (e.g. "In this article", "Sure, here is") | Medium |
| Preachy moralizing wrap-up at the end | Medium |

### Factual and Technical Accuracy

| Issue type | Severity |
|---|---|
| Factually wrong claim (incorrect number, wrong attribution, misrepresentation of a method) | Critical |
| Technical explanation that contradicts the source material | Critical |
| Benchmark number different from the source | High |
| Terminology used incorrectly or inconsistently | High |
| Claim made with no support and it is non-obvious | Medium |
| Minor imprecision that does not mislead | Low |

### Image and Diagram Integrity

Run the following command and include any output in your review:

```bash
source venv/bin/activate && python3 .pi/skills/validate-diagrams/validate_diagrams.py <article_file>
```

| Issue type | Severity |
|---|---|
| Local `![...](path)` reference points to a file that does not exist on disk | High |
| Mermaid block fails live render test via mermaid.ink (HTTP 400) | High |
| Mermaid block has syntax rule violations (unquoted parens, reserved IDs) | High |
| Mermaid block referenced as a PNG that was never generated | High |

If the validator reports `broken-img-refs > 0` or any mermaid issues, list each as a High issue.

### Teaching Article Structure (only if article type is `teaching`)

Required sections: Learning Objectives, Prerequisites, Core Concept, Algorithm / Mechanism Walkthrough, Technical Deep Dive, Benchmark Results, Practical Example, Visual Walkthrough, Ablations & Analysis, Glossary, Key Takeaways, Practice Exercises.

| Issue | Severity |
|---|---|
| Required section missing entirely | High |
| Benchmark table absent or numbers missing | High |
| Mermaid diagram absent from Algorithm section | Medium |
| Glossary missing entries for terms used in the article | Medium |
| Practice exercises missing or fewer than 3 | Medium |
| Section present but substantively empty | Medium |

### Substack Article Structure (only if article type is `substack`)

Required: opening paragraph with concrete number or problem, thesis paragraph, 4 sections, closing. Word count 1500–2500.

| Issue | Severity |
|---|---|
| Article under 1000 words | High |
| Article under 1500 words | Medium |
| No opening hook (starts with generic AI statement or "I") | High |
| Thesis not stated explicitly | High |
| Key benchmark numbers absent from evidence section | High |
| Pull quote absent | Low |
| No closing callback to the opening | Medium |

### LinkedIn Post Structure (only if article type is `linkedin`)

Required: plain text only, 150–250 words, hashtags on last line, no markdown.

| Issue | Severity |
|---|---|
| Markdown present (`#`, `**`, `-`) | High |
| Word count below 100 or above 300 | High |
| Word count below 150 or above 250 | Medium |
| No hook in first 1–2 lines | Medium |
| Hashtags missing | Medium |
| Hashtags not on last line | Low |

## Step 3: Determine Verdict

REVIEW_VERDICT is **PASS** only when there are zero Critical, zero High, and zero Medium issues.
If any Critical, High, or Medium issue exists, REVIEW_VERDICT is **NEEDS_REVISION**.

## Step 4: Write the Report

Write the report as a markdown document. The file path to save to is stated in the prompt
(e.g. `output/review-teaching.md`). Use the write tool to save it directly.

The report MUST follow this exact structure:

```
# Review: [article filename]

REVIEW_VERDICT: PASS
```

or

```
# Review: [article filename]

REVIEW_VERDICT: NEEDS_REVISION
```

Then continue with:

```
## Summary

[One sentence describing the overall quality and the main issue category found.]
[counts]: X critical, Y high, Z medium, W low issues.

## Critical Issues

[List each issue. If none, write: None.]

- **[C1]** [Clear description of the problem.] Location: [quote the offending text or section name.]

## High Issues

[List each issue. If none, write: None.]

- **[H1]** [Description.] Location: [quote or section name.]

## Medium Issues

[List each issue. If none, write: None.]

- **[M1]** [Description.] Location: [quote or section name.]

## Low Issues

[List each issue. If none, write: None.]

- **[L1]** [Description.] Location: [quote or section name.]
```

Keep issue descriptions factual and specific. Do not write vague comments like "improve clarity."
Point to the exact sentence or section where each issue occurs.
