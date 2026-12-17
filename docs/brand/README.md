# Helium brand assets

The Helium mark is a balloon that doubles as a speech bubble, carrying a voice
level: light as the gas it is named after, made for talking.

| Asset | File | Use |
|---|---|---|
| <img src="helium-mark.svg" width="48" alt=""> | [helium-mark.svg](helium-mark.svg) | The mark on its own (avatars, app headers, documentation) |
| <img src="helium-logo-on-dark.svg" width="160" alt=""> | [helium-logo-on-dark.svg](helium-logo-on-dark.svg) | Mark and wordmark on dark backgrounds |
| <img src="helium-logo-on-light.svg" width="160" alt=""> | [helium-logo-on-light.svg](helium-logo-on-light.svg) | Mark and wordmark on light backgrounds |
| <img src="app-icon.svg" width="48" alt=""> | [app-icon.svg](app-icon.svg) | App icon with rounded corners (PWA, `icon.svg`) |
| | [app-icon-full.svg](app-icon-full.svg) | Full-bleed app icon (Apple touch icon) |
| | [app-icon-maskable.svg](app-icon-maskable.svg) | Maskable PWA icon (mark inside the safe zone) |
| | [favicon.svg](favicon.svg) | Favicon: cropped mark with bolder bars for 16-32 px |
| | [badge.svg](badge.svg) | Monochrome notification badge |
| | [social-preview.html](social-preview.html) → [social-preview.png](social-preview.png) | GitHub social preview (1280 × 640) |

## Colours

| Name | Hex | Use |
|---|---|---|
| Glow cyan | `#67e8f9` | Gradient start (top left) |
| Helium blue | `#5b8cff` | Gradient middle, app accent colour |
| Discharge violet | `#a26bfa` | Gradient end (bottom right) |
| Night | `#0b0d12` | App background, icon tile |
| Mist | `#f2f4f8` | Wordmark on dark backgrounds |
| Ink | `#11151f` | Wordmark on light backgrounds |

The gradient runs diagonally from the top left to the bottom right. The
wordmark is a custom monoline lettering (stroke width 8 on a 36 unit
x-height) with the dot of the "i" in the gradient; it is drawn as SVG paths,
so no font is needed.

## Usage

- Keep clear space around the logo of at least the height of the bars inside
  the balloon.
- Do not recolour, outline, stretch or rotate the mark, and do not place it on
  busy backgrounds; use the dark or light variant that matches the background.
- Below 40 px, use the favicon variant (or the `Logo` component, which
  switches automatically) so that the bars stay legible.

## Exporting raster files

The PNG icons, `favicon.ico` and the social preview are generated from these
sources with Chromium:

```bash
cd web
npx playwright install chromium
npm run brand
```

The script (`web/scripts/export-brand.mjs`) writes to `web/public/` and
`docs/brand/social-preview.png`. Install the Inter and JetBrains Mono fonts
first so that the social preview matches the committed image.
