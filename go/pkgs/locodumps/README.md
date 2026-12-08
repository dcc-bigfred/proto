# locodumps

Reads a locomotive export and returns one `domain.Loco`. Function keys are `loco.Functions`.

```go
loco, err := locodumps.ParseFile(path)
icon := loco.Functions[0].ToBigFredIcon()
```

`ParseFile` asks each parser `CanParse`. Exactly one match is parsed. None returns `ErrUnknownFormat`. More than one returns `ErrAmbiguousFormat`.

## Formats

| Parser | File | Recognized by |
|---|---|---|
| `z21loco` | Roco Z21 `.z21loco` | ZIP containing `Loco.sqlite` |
| `pikowlan` | PIKO SmartControl WLAN set | ZIP containing a `.dat` locomotive set |
| `dcclocoexport` | DCC Loco Export `.dle` | uncompressed tar whose first entry is `metadata.json` |

Detection uses the archive contents, not the filename. Each parser also has its own `ParseFile`.

A Z21 file is a ZIP with `export/<uuid>/Loco.sqlite` and an optional photo named by `vehicles.image_name`. Function icons in that database are catalog keys such as `horn_high`, not files. The short label is `functions.shortcut`; an empty label means the Z21 app shows the icon's built-in caption.

A PIKO file is a ZIP laid out like a SmartBox microSD card: `Storage/LocoSets/<name>.dat` (JSON) and `Images/` plus `path_image`. Each function key stores an icon id such as `8`, not a text label. A companion `.txt` instruction supplies `Name` when it is present. Otherwise `Name` is the BigFred icon slug for that icon id.

A DLE file is an uncompressed tar. `metadata.json` is the first entry and describes the locomotive. `icon-small.png` follows when there is a photo. Function `icon` values are BigFred slugs. The format is specified in `dcclocoexport/SPEC.md`. `Export` writes a DLE archive and `Parse` reads one from a stream.

## Result

`domain.Loco` carries the name, DCC address, catalogue text, photo bytes (`Image`), and `Functions`. `Image` is nil when the file has no picture.

`domain.LocoFunction` is one function key:

| Field | Meaning |
|---|---|
| `Key` | DCC function number, F0 = 0 |
| `Name` | Short label from the source |
| `Button` | `ButtonLatch`, `ButtonMomentary`, or `ButtonTimed` |
| `Momentary` | True for a push-button or a timed button |
| `Duration` | Timed-button on-time; empty or `"0.0"` means no timer |
| `Icon` | Source icon key, not a BigFred slug |
| `Position` | Slot in the source function list |
| `Configured` | False for an empty slot the source still stores |

## Icons

`domain.BigFredIcons` is the BigFred function-icon catalogue, the same slugs as `bigfred/pkgs/bigfred/server/domain.FunctionIcons`.

`ToBigFredIcon` maps `Icon` onto that catalogue. Z21 names and PIKO ids that have no equivalent, including Z21 `empty` and PIKO `"0"`, become `domain.IconUnspecified`. The PIKO map covers the ids documented for the EP09 SmartControl set; other PIKO ids also become `unspecified`.
