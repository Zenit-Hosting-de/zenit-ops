# Regel 01 — Strikte `zenit-ui` Design-System- & CSS-Token-Pflicht

Jede Frontend-Datei unter `frontend/src/styles.css` und `frontend/src/app/` wird im CI-Workflow (`.github/workflows/ci.yml`), in `.agent/quality.json` und in `./scripts/self-verify.sh` automatisch gegen diese Regel geprüft. Ein einziger Treffer lässt das Quality-Gate **sofort fehlschlagen**.

---

## 1. Exakter verbotener CI-Regex (Zero-Tolerance)

Folgendes Muster darf **nirgendwo** in `frontend/src/styles.css` oder `frontend/src/app/` (inkl. Inline-Styles in `.ts`/`.html`-Dateien und Kommentaren!) vorkommen:

```regex
#[0-9a-fA-F]{3,8}|rgba?\(|hsla?\(|linear-gradient|radial-gradient|backdrop-filter|text-shadow|!important|@angular/material
```

### Konkret verboten:
- Keine Hex-Farbliterale (`#fff`, `#000000`, `#1a2b3c80`) — auch nicht in Kommentaren oder SVG-Attributen!
- Kein `rgb(...)`, `rgba(...)`, `hsl(...)`, `hsla(...)`.
- Kein `linear-gradient(...)` oder `radial-gradient(...)`.
- Kein `backdrop-filter` und kein `text-shadow`.
- Kein `!important`.
- Keine Imports oder Referenzen auf `@angular/material` — ausschließlich `@zenit-hosting/zenit-ui` (`zenit-ui`) und `@angular/cdk` (falls benötigt, z. B. Drag-and-Drop).
- Zusätzlich prüft `./scripts/self-verify.sh` (`make css-audit`) auf `::ng-deep` sowie nicht existierende Pseudo-Tokens (`--border-subtle`, `--surface-1`, `--surface-2`, `--font-sans`, `--text-2xl`, `--text-lg`, `--text-xs`).

---

## 2. Erlaubte semantische `zenit-ui`-Tokens (`var(--...)`)

Verwende ausschließlich die semantischen Design-Tokens aus `zenit-ui`, damit **Dunkel**, **Hell**, **Hoher Kontrast** und alle **8 Akzentfarben** (`ZTheme`) ohne Nacharbeit perfekt funktionieren:

### Flächen, Rahmen & Text
- **Hintergründe & Flächen:** `var(--bg)`, `var(--surface)`, `var(--surface-raised)`, `var(--surface-hover)`, `var(--scrim)`
- **Text:** `var(--text)`, `var(--text-muted)`, `var(--text-subtle)`, `var(--on-accent)`
- **Rahmen & Fokus:** `var(--border)`, `var(--border-control)`, `var(--focus)`
- **Schatten:** `var(--shadow-overlay)`

### Semantische Farben & Akzente
- **Akzent:** `var(--accent)`, `var(--accent-hover)`, `var(--accent-subtle)`, `var(--accent-text)`
- **Status:** `var(--success)`, `var(--success-subtle)`, `var(--warning)`, `var(--warning-subtle)`, `var(--danger)`, `var(--danger-subtle)`, `var(--info)`, `var(--info-subtle)`
- **Charts / Provider-Akzente:** `var(--chart-1)`, `var(--chart-2)`, `var(--chart-3)`, `var(--chart-4)`

### Typografie, Abstände, Radien & Layout
- **Schriften:** `var(--font-display)`, `var(--font-body)`, `var(--font-mono)`
- **Abstände:** `var(--space-1)` bis `var(--space-9)`
- **Radien:** `var(--radius-sm)`, `var(--radius-md)`, `var(--radius-full)`
- **Steuerelemente & Shell:** `var(--control-sm)`, `var(--control-md)`, `var(--control-lg)`, `var(--header)`, `var(--sidebar)`, `var(--container)`, `var(--z-header)`, `var(--z-overlay)`, `var(--z-stickybar)`, `var(--z-toast)`

---

## 3. Verifikation vor Abschluss

Prüfe nach jeder CSS-/Template-/Komponenten-Änderung direkt per `make css-audit` (`./scripts/self-verify.sh --css-only`) oder:

```sh
if grep -rnE '#[0-9a-fA-F]{3,8}|rgba?\(|hsla?\(|linear-gradient|radial-gradient|backdrop-filter|text-shadow|!important|@angular/material' frontend/src/styles.css frontend/src/app/; then
  echo "VIOLATION DETECTED" >&2
  exit 1
fi
```
