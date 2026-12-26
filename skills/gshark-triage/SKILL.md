---
name: gshark-triage
description: Operate a deployed GShark instance using gshark-cli — inspect scan health, triage unprocessed secret-leak alerts, ignore noisy repositories or rules, and draft or submit HackerOne bounty reports.
---

# GShark Daily Triage Skill

Use `gshark-cli` directly (JSON output by default) to inspect scan status, triage unprocessed findings, tune noisy rules, and draft bounty reports.

## Prerequisites
- `gshark-cli` installed and authenticated (`gshark-cli auth status`; if unauthenticated, run `gshark-cli auth login --server <url>`).
- Never use discovered third-party credentials to authenticate against live external accounts without explicit authorization.

## 1. Check Scan Health & Queue Size
```bash
gshark-cli scans overview
gshark-cli results list --status 0 --limit 20
```
- Verify `abnormal: 0` in `scans overview`.
- Status codes: `0` = unprocessed, `1` = confirmed/processed, `2` = ignored.

## 2. Screen Large Unprocessed Queues
When the unprocessed queue is large (`total > 50`), export once to a local JSONL file for offline grouping by `programHandle`, `keyword`, `ruleId`, and `validationStatus`:
```bash
gshark-cli results export --status 0 --include-sensitive --file /tmp/gshark-unprocessed.jsonl
```
Prioritize in this order:
1. `validationStatus == "valid"` (auto-verified live credentials).
2. Non-test, non-documentation files in repositories belonging to the target organization or containing real-looking secret assignments.
3. Bulk noise (test suites, docs, placeholders, substring false positives).

## 3. Triage Actions
- **Confirm findings**:
  ```bash
  gshark-cli results set-status <ID> [<ID>...] --status processed
  ```
- **Ignore noise** (up to 100 IDs per call):
  ```bash
  gshark-cli results set-status <ID> [<ID>...] --status ignored
  ```
- **Ignore an entire noisy repository** (adds a `blacklist/repo` filter and marks all existing findings from that repo as ignored):
  ```bash
  gshark-cli results ignore-repo owner/repo
  ```
- **Disable noisy rules** (supports multiple IDs):
  ```bash
  gshark-cli rules disable <ID> [<ID>...]
  ```
- **Bind a rule to a bounty program**:
  ```bash
  gshark-cli rules update <ID> --platform hackerone --handle <handle> --program-url https://hackerone.com/<handle>/reports/new
  ```

## 4. Draft or Submit Bounty Reports
- Generate an AI-assisted report draft (falls back to template if AI is unavailable):
  ```bash
  gshark-cli results report <ID> --evidence "<verification summary>"
  ```
- Submit directly to HackerOne (requires HackerOne username + API token in System Settings):
  ```bash
  gshark-cli results report <ID> --evidence "<verification summary>" --severity high --submit
  ```
