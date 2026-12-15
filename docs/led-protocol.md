# Glass Forge LED protocol (version 1)

Between Glass Forge (`internal/ledout`) and the Glass Forge LED firmware
(`firmware/glassforge-led`, GPL-3.0) running on an Arduino. The firmware
lights the cockpit lamps (caution panel, eyebrow warnings, AOA and AR/NWS
indexers, gear lights, button lamps) that Glass Forge reads from BMS.

## Link

- USB serial, **115200 baud, 8N1**, no flow control.
- Uno, Nano, Mega 2560: the board resets when the port opens (DTR). The
  bootloader runs about 1 s, then the firmware sends a **HELLO** on its own.
- Pro Micro / Leonardo (ATmega32U4, native USB): no reset on open; the
  firmware answers the HELLO request.

## Framing

```
0x7E  type  length  payload[length]  crc
```

- `length` 0…255.
- `crc` = CRC-8, polynomial 0x07, initial value 0x00, no reflection, over
  `type`, `length` and the payload (check value of "123456789": 0xF4).
- A type outside the protocol right after 0x7E ends the message at once
  (0x7E in noise). A wrong CRC drops the message; Glass Forge searches the
  bytes after the false start again. The firmware drops a half message when
  no byte came for 100 ms.
- Little endian for the 16-bit values.

## Messages

Host → board (reply type = request | 0x80):

| Type | Name   | Payload | Reply |
| ---- | ------ | ------- | ----- |
| 0x01 | HELLO  | none | 0x81 HELLO |
| 0x02 | CONFIG | wiring (below) | 0x82: status, offending pin (0xFF = none), outputs (u16) |
| 0x03 | FRAME  | bitmap of the outputs | none |
| 0x04 | TEST   | output index (u16); 0xFFFF = all on, 0xFFFE = all off | 0x84: status |
| 0x05 | PING   | none | 0x85: frames received (u16), CRC errors (u16), uptime s (u16) |
| 0x06 | NEWID  | none | 0x81 HELLO with the new id |

Board → host, unsolicited: 0x81 HELLO at start; 0x8E ERROR (code, type):
1 = CRC, 2 = unknown type, 3 = length.

### HELLO (0x81), 23 bytes

| Bytes | Meaning |
| ----- | ------- |
| 0-3   | "GFLD" |
| 4     | protocol version (1) |
| 5     | board: 1 = ATmega328P (Uno, Nano), 2 = ATmega2560 (Mega), 3 = ATmega32U4 (Pro Micro, Leonardo) |
| 6-8   | firmware major, minor, patch |
| 9     | capabilities: 0x01 direct pins, 0x02 MAX7219, 0x04 active low per pin, 0x08 NEWID |
| 10    | number of digital pins (NUM_DIGITAL_PINS) |
| 11    | direct outputs at most (18 / 68 / 30) |
| 12    | MAX7219 at most (4) |
| 13-20 | serial id: 8 random bytes kept in EEPROM (bytes 0-1 "GF", 2-9 id) |
| 21-22 | outputs of the current configuration (0 = not configured) |

The serial id is drawn at the first start (noise of the analog inputs and
timer jitter) and survives reflashing. Glass Forge recognises **this**
board by it, whatever its COM port. Two boards with the same id (an EEPROM
copied with a programmer): Glass Forge uses the first and offers NEWID for
the other.

### CONFIG (0x02)

```
n, (pin, flags) × n, maxCount, din, clk, cs, intensity
```

- `n` direct outputs, `flags` bit 0 = active low (lit when the pin is LOW).
- `maxCount` 0…4 MAX7219 daisy-chained on `din`, `clk`, `cs`; `intensity`
  0…15.
- Refused (status, pin): 1 length, 2 no such pin, 3 pin used twice, 4 pin 0/1
  on Uno / Nano / Mega (USB serial), 5 too many. A refused CONFIG leaves the
  previous one.
- The configuration lives in RAM: Glass Forge sends it after each HELLO.
  Pins are set to their OFF level before they become outputs; the pins of a
  previous configuration go back to inputs.

### Output numbering (FRAME, TEST)

- Outputs 0…n-1: the direct pins, in CONFIG order.
- Then MAX7219 output `n + 64 × chip + 8 × digit + segment`: chip 0 is the
  one wired to the Arduino, digit 0…7 = DIG0…DIG7, segment 0…7 = DP, A, B,
  C, D, E, F, G (register bit 7…0). Glass Forge shows it as
  `MAX1 DIG3 SEG B`.
- FRAME bitmap: output i = byte i / 8, bit i % 8 (LSB first). Missing bytes
  are OFF. One Uno frame with 12 pins and 4 MAX7219 = 34 bytes.

## Safety

- **Watchdog**: everything OFF when no FRAME or TEST came for 2 s (Glass
  Forge closed, cable pulled, PC asleep). PING does not count.
- The MAX7219 chain is set again every 2 s (a glitch on long wires).
- Glass Forge sends a FRAME 20 times a second when something changed, and
  at least every 500 ms otherwise.
- TEST lights one output (or all) until the next FRAME / TEST; Glass Forge
  pauses its frames to that board for the test duration.

## Discovery (Glass Forge)

- Only while the module "LED outputs" is on.
- Every port is opened once (Bluetooth ports are skipped: opening them may
  hang). A port another program holds cannot be opened: reported "in use",
  left alone.
- Listen 1.7 s for the boot HELLO, then send a HELLO request (4 bytes) every
  0.6 s; give up at 4 s and close the port. **Nothing else is ever sent to
  a port that did not answer HELLO.**
- Afterwards only new ports (a board plugged in) are asked, every 5 s. A
  port that did not answer is not opened again (it may be another program's
  Arduino: opening it resets it) until the user clicks Scan ports.

## Flashing (`internal/avrflash`)

Only when the user clicks Flash (with a warning). Firmware embedded in
Glass Forge (`internal/ledout/firmware/*.hex`, built by
`tools/build-firmware.sh`).

| Board | Protocol | Baud | Reset |
| ----- | -------- | ---- | ----- |
| Uno, Nano (Optiboot) | STK500v1 | 115200 | DTR pulse |
| Nano, old bootloader | STK500v1 | 57600 | DTR pulse |
| Mega 2560 | STK500v2 | 115200 | DTR pulse |
| Pro Micro 5 V, Leonardo | AVR109 (Caterina) | 57600 | open at 1200 baud, DTR off, close: the bootloader shows its own port for 8 s |

The chip signature is checked before anything is written; every page is
read back after the write. Pro Micro **3.3 V / 8 MHz** is not supported (the
firmware is built for 16 MHz).
