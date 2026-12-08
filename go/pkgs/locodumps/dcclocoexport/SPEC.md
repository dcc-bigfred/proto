# DCC Loco Export (DLE) version 1

A DLE file is one uncompressed ustar archive. The conventional filename extension is `.dle`. Readers identify the format by content: the first archive entry is `metadata.json`.

## Members

Entries are regular files at the archive root. Names containing `..` are invalid. The writer emits them in this order so a reader can consume an `io.Reader` without seeking:

1. `metadata.json` — locomotive and function keys. Required.
2. `icon-small.png` — locomotive photo. Omitted when the locomotive has no picture.

The JSON document does not embed image bytes. After a successful read, `imageName` is `icon-small.png` when that member is present, and empty otherwise.

Unknown regular files are ignored. Directories and special entries are rejected.

## metadata.json

UTF-8 JSON. Whitespace is insignificant. `formatVersion` must be `1`.

| Field | Type | Meaning |
|---|---|---|
| `formatVersion` | number | `1` |
| `id` | string | BigFred vehicle id, such as `V-…`. Empty when unset |
| `externalId` | string or null | Id assigned by an external catalogue |
| `source` | string | System that assigned `externalId`, such as `local` |
| `name` | string | Short locomotive name |
| `address` | number | DCC address |
| `kind` | string | Vehicle class, such as `loco` or `wagon` |
| `number` | string | Road number or inventory tag |
| `carrier` | string | Carrier |
| `assignment` | string | Assignment |
| `revisionDate` | string or null | RFC3339 timestamp |
| `epoch` | string | Modelling epoch, such as `V`. Empty when unset |
| `rp1Function` | number | F0–F31 index for the dead-man's RP1 action |
| `emergencyLightsFunction` | number | F0–F31 index for emergency lights |
| `deadManSwitchOption` | string | `stop`, `stop_horn`, or `stop_horn_emergency_lights` |
| `templateId` | number or null | Function template id |
| `functionsDetachedAt` | string or null | RFC3339 timestamp set after functions are copied off the template |
| `functions` | object | Function keys. Each property name is `F` plus the DCC function number, such as `F0` or `F12`. Property order is not significant |

Each function:

| Field | Type | Meaning |
|---|---|---|
| `name` | string | Short label. Empty when the key has only an icon |
| `momentary` | boolean | True while the key is held or for `duration` |
| `duration` | string | Timed-button on-time. Empty or `"0.0"` means no timer |
| `icon` | string | BigFred icon slug, such as `light` or `horn_high`. An unknown slug is kept and does not fail the import |
| `position` | number | Slot in the function list |

`icon` is a BigFred catalogue slug, not a Z21 icon name or a PIKO numeric id.

## Limits

`metadata.json` is at most 1 MiB. `icon-small.png` is at most 32 MiB and must begin with the PNG signature.

## Example

```json
{
  "formatVersion": 1,
  "id": "V-1",
  "externalId": null,
  "source": "local",
  "name": "EP09-016",
  "address": 3,
  "kind": "loco",
  "number": "EP09-016",
  "carrier": "PKP",
  "assignment": "MD Warszawa",
  "revisionDate": "2007-06-01T00:00:00Z",
  "epoch": "V",
  "rp1Function": 2,
  "emergencyLightsFunction": 0,
  "deadManSwitchOption": "stop",
  "templateId": null,
  "functionsDetachedAt": null,
  "functions": {
    "F0": {
      "name": "Lights",
      "momentary": false,
      "duration": "",
      "icon": "light",
      "position": 0
    }
  }
}
```
