# Domain Docs

## Before exploring

- Read `GLOSSARY-MAP.md` at the repository root, then read each glossary relevant to the topic.
- Read relevant shared decisions in `docs/adr/` and case decisions in `cases/<case-name>/docs/adr/`.
- If a glossary or decision directory is missing, proceed. Create domain documentation when terms or decisions are resolved.

## Layout

Each case has its own context. Add each new case glossary to `GLOSSARY-MAP.md`.

```text
/
├── GLOSSARY-MAP.md
├── docs/adr/                      # Shared decisions
└── cases/
    └── process-panel/
        ├── GLOSSARY.md
        └── docs/adr/              # Case-specific decisions
```

## Vocabulary and decisions

Use the relevant glossary's terms when naming domain concepts. If a term is missing, consider whether the concept belongs in the glossary.

Flag conflicts with existing architecture decision records (ADRs) explicitly.
