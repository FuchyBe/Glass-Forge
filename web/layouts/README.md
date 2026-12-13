# web/layouts — cockpit layout data

`f16.json` cuts the F-16 cockpit layout images into panels and places the
switches on them; `f15c.json` does the same for the F-15C sheet. Glass Forge
uses them to show where a control is and which key-file family it learns.

**No image is stored here.** The layout pictures (F-16 artwork by Martin
"Pegasus" Schmitt — xflight.de; F-15C artwork by Falcon BMS / Benchmark Sims)
are read from the user's BMS install:
`Docs/02 Aircraft Manuals & Checklists/01 F-16/F-16 Cockpit Layouts/<variant>.tif`
and `Docs/02 Aircraft Manuals & Checklists/02 F-15C/F-15C Cockpit Layout/F-15C_Pit.png`.
Only coordinates live in the repository.

## Coordinates

Every `rect` is `[x, y, w, h]` in pixels of the full image (origin
top-left): 4220 × 5200 for the 8 F-16 layouts, which share the same
geometry, 4464 × 6560 for the F-15C (`image` in each file). Scale the rects
if the image is shown smaller.

## Structure

- `panels`: `id`, `name`, `group` (Glareshield, Main instrument panel, Left
  aux console, Left console, Right aux console, Right console, Seat) and
  `rect`, drawn around the physical panel. Blank plates, storage areas and
  instruments with no switches are panels too. Optional `art`: a drawing of
  this folder (`"art/seat-aces2.svg"`, served at `/layouts/art/…`) that the
  page shows for the panel instead of a crop of the cockpit picture; the
  `rect` of the panel is then the size of the drawing (`[0, 0, 620, 640]`)
  and the `rect` of its switches are in the drawing's pixels. The panel is in
  the panel list and in Panel view, not on the full cockpit picture.
  `seat_aces`, "EJECTION SEAT (ACES II)", is one (the seat is not on the F-16
  pictures, and the F-15C one is too small for its controls): safety lever
  (`SimSeatOn` ARMED / `SimSeatOff` SAFE), ejection handle (`SimEject`, one
  push held) and SEAT ADJ (`SimSeatUp` / `SimSeatDown`), the same on both
  aircraft, and nowhere else. Its canopy controls stay on the left wall of
  the F-16 picture (`canopy_man`).
- `switches`: `panel`, then `family` (exact name of a family from the BMS
  key file, the id Glass Forge learns), or `callbacks` (from `3dButtons.dat`)
  when no family exists, and `rect` drawn tightly around the control.
  Optional: `name`, `use`, `positions`, `labels` (see below).
- `base` is `f16a_mlu_be` (Belgian MLU). `variants` lists only the changes
  for the other layouts:
  - `extends`: apply that variant first (chains are allowed);
  - `removePanels`: these panels and their switches are removed;
  - `panels`: added, or replace the panel with the same `id`;
  - `replaceSwitchesOf`: the inherited switches of these panels are dropped;
    the variant's `switches` for these panels replace them.
  `f16a_mlu_be` uses the base as it is.

## Which key file a layout reads

A family name is looked up in the key files of the layout's aircraft first:
the F-16 layouts in the F-16 key files (`BMS - Auto.key`…), the F-15C layout
in the F-15C ones (`BMS - Auto-F15ABCD.key`…), then in all the others. The
same callback can be in a family of each aircraft (`ExtinguishMasterCaution`
is `EYE: MASTER CAUTION Button` for the F-16 and `MCCP: MASTER CAUTION
Button` for the F-15C), so write the family name of the aircraft's own key
file. The state of the F-15C switches is read in the F-15C twin of the key
file checked in Troubleshoot, and a switch learned on the F-15C layout is
written into `Glass Forge-F15ABCD.key`.

## Entries with `callbacks`

For a control whose commands have no family (no " - " in their key-file
description, or only in `3dButtons.dat`):

```json
{"panel": "seat_aces", "callbacks": ["SimSeatUp", "SimSeatDown"], "name": "SEAT ADJ", "rect": [326, 474, 28, 38]}
```

It is shown, learned and written into Glass Forge.key like a family. Its id
(in the profile and the page) is `CB: ` + the callbacks joined by ` + `
(`CB: SimSeatUp + SimSeatDown`): changing the list makes it a new switch.
One callback is a push button; several are one button each (a keypad key,
the two sides of a rocker), or a latching switch with `"use": "explicit"`.
`name` is what the page shows; without it, the key-file descriptions of the
callbacks, else the callbacks themselves.

## `use` and `positions`: how a switch is learned

Without them, Glass Forge decides from the key-file labels:

- two explicit positions or more (ON / OFF, NORM / OFF / AFT…): a latching
  switch or rotary, one position per detent. Exception: an ON / OFF detent on
  a volume or brightness knob (COMM 1, ILS, HMCS) is learned as its Incr /
  Decr pair, for an encoder;
- else every command is a button of its own (Step Up / Step Down, Tilt Up /
  Center / Tilt Down…). Toggles and cycles are dropped when other commands
  exist (an encoder has two outputs); a single command is a push button, with
  its "Release" command if the family has one.

The cockpit page and the learning session always show the same positions.

`use` (optional) tells what the physical control is:

| `use` | Control | Learned as |
| --- | --- | --- |
| `"toggle"` | push button with alternate action | the family's Toggle (or Cycle) command, one push button |
| `"steps"` | rocker, encoder, spring-loaded knob | the Incr / Decr (Step Up / Step Down) pair, two buttons |
| `"explicit"` | latching switch, rotary | the explicit positions, one per detent |

```json
{"panel": "twa", "family": "TWA: POWER Button", "use": "toggle", "rect": [...]}
{"panel": "cmds", "family": "CMDS: PRGM Knob", "use": "steps", "rect": [...]}
{"panel": "audio1", "family": "AUDIO1: COMM 1 Knob", "use": "explicit", "rect": [...]}
```

`positions` (optional) lists the callbacks learned, in panel order (top to
bottom, left to right, or clockwise), and overrides the choice above. A
callback of another family of the same aircraft may be listed; its label
comes from its own family. One callback is a push button; two where the
second is a "Release" command are a push button and its release; otherwise
the list is a latching switch if every callback is an explicit position (or
with `"use": "explicit"`), else one button per callback.

```json
{"panel": "misc", "family": "MISC: ROLL Switch", "positions": ["SimLeftAPUp", "SimLeftAPMid"], "rect": [...]}
{"panel": "seat_aces", "family": "SEAT: EJECT Handle", "positions": ["SimEject"], "rect": [...]}
{"panel": "engine", "family": "ENG: L ENGINE MASTER Switch", "positions": ["SimF15EngineMasterSwitchLeftOnGuardClosed", "SimF15EngineMasterSwitchLeftOff"], "use": "explicit", "rect": [...]}
```

`labels` (optional) renames a position by callback, when the key file's own
label is wrong or misleading for the control. It changes what the page shows
and what the learning session asks, not the command:

```json
{"panel": "seat_aces", "family": "SEAT: Safety Lever", "positions": ["SimSeatOn", "SimSeatOff"],
 "labels": {"SimSeatOn": "ARMED", "SimSeatOff": "SAFE"}, "rect": [...]}
```

A `use` the family cannot follow (no Toggle, no Incr / Decr pair, fewer than
two explicit positions) falls back to the default; the page shows why in
the selected switch ("Layout: …"). Changing `use` or `positions` changes
what is learned next time; switches already learned keep their lines until
they are learned again.

## Fixing a rect

1. Open the layout image in any viewer that shows pixel coordinates (GIMP,
   Paint.NET, IrfanView) at full size.
2. Read the top-left corner and the size of the control, then edit
   `[x, y, w, h]` in `f16.json`. If the change only applies to one layout,
   edit the entry in that variant (or add one there).
3. A family name must match the key file exactly. A family (or a
   `callbacks` list) appears at most once per resolved layout.
