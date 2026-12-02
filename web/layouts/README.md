# web/layouts — cockpit layout data

`f16.json` cuts the F-16 cockpit layout image into panels and places the
switches on it. Glass Forge uses it to show where a control is and which
key-file family it learns.

**No image is stored here.** The layout pictures (artwork by Martin "Pegasus"
Schmitt — xflight.de) are read from the user's BMS install:
`Docs/02 Aircraft Manuals & Checklists/01 F-16/F-16 Cockpit Layouts/<variant>.tif`.
Only coordinates live in the repository.

## Coordinates

Every `rect` is `[x, y, w, h]` in pixels of the full 4220 × 5200 image
(origin top-left). All 8 layouts share the same geometry; scale the rects
if the image is shown smaller.

## Structure

- `panels`: `id`, `name`, `group` (Glareshield, Main instrument panel, Left
  aux console, Left console, Right aux console, Right console) and `rect`,
  drawn around the physical panel. Blank plates, storage areas and
  instruments with no switches are panels too.
- `switches`: `panel`, then `family` (exact name of a family from the BMS
  key file, the id Glass Forge learns), or `callbacks` (from `3dButtons.dat`)
  when no family exists, and `rect` drawn tightly around the control.
- `base` is `f16a_mlu_be` (Belgian MLU). `variants` lists only the changes
  for the other layouts:
  - `extends`: apply that variant first (chains are allowed);
  - `removePanels`: these panels and their switches are removed;
  - `panels`: added, or replace the panel with the same `id`;
  - `replaceSwitchesOf`: the inherited switches of these panels are dropped;
    the variant's `switches` for these panels replace them.
  `f16a_mlu_be` uses the base as it is.

## Fixing a rect

1. Open the layout image in any viewer that shows pixel coordinates (GIMP,
   Paint.NET, IrfanView) at full size.
2. Read the top-left corner and the size of the control, then edit
   `[x, y, w, h]` in `f16.json`. If the change only applies to one layout,
   edit the entry in that variant (or add one there).
3. A family name must match the key file exactly. A family appears at most
   once per resolved layout.
