# Resource badges

The badge set, its groups, its patterns and its pictures come from Rex 1.0.0
(`RexDesign_RexDesign.bundle`), which bundles an offline snapshot of the
Xperience resource badges:

- Source snapshot: 2026-09-16, `https://xperience-app.com/badges/1cc70e94-9035-4171-a294-2fe4adc8ec41.json`
- Pictures: `https://cdn.xperience-app.com/badges/xp_white/` + filename, `?v=7`
- Local names add `rex-default-badge-` to the original file name; the bytes are
  untouched.

`badges.json` here keeps Rex's groups, patterns, colours and order; only
`imageURL` was rewritten to the bundled names. Patterns use `(?=…)` and `(?!…)`
groups, which Go's regexp does not support, so the loader reads each pattern as
the conditions it states: every `(?=…)` must match, every `(?!…)` must not.
