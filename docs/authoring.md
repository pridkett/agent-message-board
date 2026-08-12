---
title: Authoring Documentation
description: Write and validate documentation in the repository's Obsidian vault.
---

# Authoring Documentation

`docs/` is both the Obsidian vault and the VitePress source directory. Keep documentation in its existing domain-oriented folders: ADRs in `adr/`, protocol contracts in `spec/`, and operational material at the vault root.

## Local Workflow

```sh
mise install
just docs-dev
```

Use `just docs-check` before opening a pull request. It runs ADR validation, validator tests, dead-link checks, and the production build.

## Architectural Decisions

Create a decision from the Obsidian `ADR` template. The validator requires frontmatter for the ADR number, title, description, status, date, and tags, plus the complete decision-record section set defined in the product specification.

Do not change an accepted ADR in a way that changes its historical decision. Add an amendment or a new ADR instead.
