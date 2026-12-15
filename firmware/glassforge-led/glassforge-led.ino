// Glass Forge LED firmware: lights the cockpit lamps of a Falcon BMS pit
// (caution panel, eyebrow warnings, indexers, gear lights, button lamps)
// from Glass Forge, over the USB serial port of a cheap Arduino.
//
// Copyright (C) 2026 Fabian Fuchs (Cross-Tell) and the Glass Forge
// contributors.
//
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version.
//
// This program is distributed in the hope that it will be useful, but
// WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY
// or FITNESS FOR A PARTICULAR PURPOSE. See the GNU General Public License for
// more details: <https://www.gnu.org/licenses/>.
//
// Boards: Arduino Uno / Nano (ATmega328P, 16 MHz), Mega 2560, Pro Micro
// 5 V / 16 MHz and Leonardo (ATmega32U4, native USB).
//
// Outputs: direct pins (active high, or active low per pin) and up to four
// daisy-chained MAX7219 (8 digits x 8 segments = 64 LEDs each).
//
// Protocol (115200 baud, see docs/led-protocol.md in the Glass Forge repo):
//   0x7E, type, length, payload[length], CRC-8 (poly 0x07, init 0) of
//   type, length and payload.
// Nothing is lit until Glass Forge sends CONFIG then FRAME, and everything
// goes dark when no FRAME / TEST came for 2 s (Glass Forge closed, cable
// pulled, BMS gone).

#include <Arduino.h>
#include <avr/eeprom.h>

#define FW_MAJOR 1
#define FW_MINOR 0
#define FW_PATCH 0
#define PROTO_VERSION 1

#if defined(__AVR_ATmega2560__)
#define BOARD_KIND 2
#define MAX_DIRECT 68
#elif defined(__AVR_ATmega32U4__)
#define BOARD_KIND 3
#define MAX_DIRECT 30
#elif defined(__AVR_ATmega328P__)
#define BOARD_KIND 1
#define MAX_DIRECT 18
#else
#error "Glass Forge LED: unsupported board (Uno, Nano, Mega 2560, Pro Micro, Leonardo)"
#endif

#define MAX_CHAIN 4
#define WATCHDOG_MS 2000
#define BYTE_GAP_MS 100

// Messages.
#define SOF 0x7E
#define T_HELLO 0x01
#define T_CONFIG 0x02
#define T_FRAME 0x03
#define T_TEST 0x04
#define T_PING 0x05
#define T_NEWID 0x06
#define T_REPLY 0x80 // reply = request | 0x80
#define T_ERROR 0x8E

// Capabilities (HELLO byte 9).
#define CAP_DIRECT 0x01
#define CAP_MAX7219 0x02
#define CAP_ACTIVE_LOW 0x04
#define CAP_NEWID 0x08

// CONFIG_ACK status.
#define ST_OK 0
#define ST_LENGTH 1
#define ST_BAD_PIN 2
#define ST_PIN_TWICE 3
#define ST_RESERVED_PIN 4
#define ST_TOO_MANY 5

// Errors (T_ERROR payload byte 0).
#define ERR_CRC 1
#define ERR_TYPE 2
#define ERR_LENGTH 3

// EEPROM: "GF" then the 8-byte serial id of this board.
#define EE_MAGIC 0
#define EE_SERIAL 2

static uint8_t serialId[8];

static uint8_t nDirect;
static uint8_t dPin[MAX_DIRECT];
static uint8_t dLow[MAX_DIRECT]; // 1 = active low
static uint8_t nMax;
static uint8_t maxDin, maxClk, maxCs, maxIntensity;
static uint8_t maxRows[MAX_CHAIN][8];
static uint8_t maxShown[MAX_CHAIN][8];
static bool maxDirty;
static uint32_t lastFrame;
static uint32_t lastMaxInit;
static bool lit; // something may be lit (watchdog has work to do)
static uint16_t frames, crcErrors;

// ---- serial id ----------------------------------------------------------

static uint8_t crc8(uint8_t crc, uint8_t b) {
  crc ^= b;
  for (uint8_t i = 0; i < 8; i++) crc = (crc & 0x80) ? (uint8_t)((crc << 1) ^ 0x07) : (uint8_t)(crc << 1);
  return crc;
}

static void newSerialId() {
  // Entropy: the noise of the analog inputs and the jitter of micros().
  uint32_t h = 2166136261UL ^ micros();
  for (uint8_t k = 0; k < 8; k++) {
    for (uint8_t i = 0; i < 24; i++) {
      h ^= (uint32_t)analogRead(A0 + (i % 4)) << (i % 13);
      h *= 16777619UL;
      h ^= micros();
      h *= 16777619UL;
    }
    serialId[k] = (uint8_t)(h ^ (h >> 8) ^ (h >> 16) ^ (h >> 24));
  }
  for (uint8_t k = 0; k < 8; k++) eeprom_update_byte((uint8_t *)(EE_SERIAL + k), serialId[k]);
  eeprom_update_byte((uint8_t *)EE_MAGIC, 'G');
  eeprom_update_byte((uint8_t *)(EE_MAGIC + 1), 'F');
}

static void loadSerialId() {
  bool ok = eeprom_read_byte((uint8_t *)EE_MAGIC) == 'G' && eeprom_read_byte((uint8_t *)(EE_MAGIC + 1)) == 'F';
  uint8_t ors = 0, ands = 0xFF;
  for (uint8_t k = 0; k < 8; k++) {
    serialId[k] = eeprom_read_byte((uint8_t *)(EE_SERIAL + k));
    ors |= serialId[k];
    ands &= serialId[k];
  }
  if (!ok || ors == 0 || ands == 0xFF) newSerialId();
}

// ---- sending ------------------------------------------------------------

static void send(uint8_t type, const uint8_t *p, uint8_t n) {
  uint8_t crc = crc8(crc8(0, type), n);
  Serial.write(SOF);
  Serial.write(type);
  Serial.write(n);
  for (uint8_t i = 0; i < n; i++) {
    Serial.write(p[i]);
    crc = crc8(crc, p[i]);
  }
  Serial.write(crc);
}

static uint16_t totalOutputs() { return (uint16_t)nDirect + (uint16_t)nMax * 64; }

static void sendHello() {
  uint8_t p[23];
  p[0] = 'G'; p[1] = 'F'; p[2] = 'L'; p[3] = 'D';
  p[4] = PROTO_VERSION;
  p[5] = BOARD_KIND;
  p[6] = FW_MAJOR; p[7] = FW_MINOR; p[8] = FW_PATCH;
  p[9] = CAP_DIRECT | CAP_MAX7219 | CAP_ACTIVE_LOW | CAP_NEWID;
  p[10] = NUM_DIGITAL_PINS;
  p[11] = MAX_DIRECT;
  p[12] = MAX_CHAIN;
  for (uint8_t k = 0; k < 8; k++) p[13 + k] = serialId[k];
  uint16_t t = totalOutputs();
  p[21] = t & 0xFF; p[22] = t >> 8;
  send(T_HELLO | T_REPLY, p, sizeof p);
}

// ---- MAX7219 --------------------------------------------------------------

static void maxShift(uint8_t b) {
  for (uint8_t i = 0; i < 8; i++) {
    digitalWrite(maxDin, (b & 0x80) ? HIGH : LOW);
    b <<= 1;
    digitalWrite(maxClk, HIGH);
    digitalWrite(maxClk, LOW);
  }
}

// maxAll writes reg/val to every device of the chain.
static void maxAll(uint8_t reg, uint8_t val) {
  digitalWrite(maxCs, LOW);
  for (uint8_t d = 0; d < nMax; d++) { maxShift(reg); maxShift(val); }
  digitalWrite(maxCs, HIGH);
}

// maxRow writes digit row r of every device. Device 0 is the one wired to
// the Arduino: its bytes go out last.
static void maxRow(uint8_t r) {
  digitalWrite(maxCs, LOW);
  for (int8_t d = nMax - 1; d >= 0; d--) {
    maxShift(r + 1);
    maxShift(maxRows[d][r]);
    maxShown[d][r] = maxRows[d][r];
  }
  digitalWrite(maxCs, HIGH);
}

static void maxInit() {
  if (!nMax) return;
  maxAll(0x0F, 0);            // display test off
  maxAll(0x09, 0);            // no decode
  maxAll(0x0B, 7);            // scan all 8 digits
  maxAll(0x0A, maxIntensity); // brightness
  maxAll(0x0C, 1);            // normal operation
  for (uint8_t r = 0; r < 8; r++) maxRow(r);
  lastMaxInit = millis();
}

static void maxFlush() {
  if (!nMax || !maxDirty) return;
  for (uint8_t r = 0; r < 8; r++) {
    bool ch = false;
    for (uint8_t d = 0; d < nMax; d++) ch |= maxRows[d][r] != maxShown[d][r];
    if (ch) maxRow(r);
  }
  maxDirty = false;
}

// ---- outputs --------------------------------------------------------------

static void setOutput(uint16_t i, bool on) {
  if (i < nDirect) {
    digitalWrite(dPin[i], (on != (dLow[i] != 0)) ? HIGH : LOW);
    return;
  }
  i -= nDirect;
  uint8_t d = i >> 6, r = (i >> 3) & 7, c = i & 7;
  if (d >= nMax) return;
  uint8_t bit = 0x80 >> c; // col 0 = SEG DP, 1 = A … 7 = G
  uint8_t v = on ? (maxRows[d][r] | bit) : (maxRows[d][r] & ~bit);
  if (v != maxRows[d][r]) {
    maxRows[d][r] = v;
    maxDirty = true;
  }
}

static void allOutputs(bool on) {
  uint16_t t = totalOutputs();
  for (uint16_t i = 0; i < t; i++) setOutput(i, on);
  maxFlush();
  lit = on;
}

static void releasePins() {
  allOutputs(false);
  for (uint8_t i = 0; i < nDirect; i++) pinMode(dPin[i], INPUT);
  if (nMax) {
    maxAll(0x0C, 0); // shutdown
    pinMode(maxDin, INPUT);
    pinMode(maxClk, INPUT);
    pinMode(maxCs, INPUT);
  }
  nDirect = 0;
  nMax = 0;
}

static bool reservedPin(uint8_t p) {
#if BOARD_KIND == 3
  (void)p;
  return false; // USB serial: pins 0 and 1 are free
#else
  return p == 0 || p == 1; // RX / TX of the USB serial
#endif
}

// applyConfig checks then applies a CONFIG payload. Returns the status;
// *bad is the offending pin.
static uint8_t applyConfig(const uint8_t *p, uint8_t n, uint8_t *bad) {
  *bad = 0xFF;
  if (n < 6) return ST_LENGTH;
  uint8_t nd = p[0];
  if (nd > MAX_DIRECT) return ST_TOO_MANY;
  if (n != 1 + 2 * nd + 5) return ST_LENGTH;
  const uint8_t *m = p + 1 + 2 * nd;
  uint8_t nm = m[0];
  if (nm > MAX_CHAIN) return ST_TOO_MANY;
  uint8_t used[(NUM_DIGITAL_PINS + 7) / 8];
  memset(used, 0, sizeof used);
  for (uint8_t i = 0; i < nd + (nm ? 3 : 0); i++) {
    uint8_t pin = i < nd ? p[1 + 2 * i] : m[1 + (i - nd)];
    *bad = pin;
    if (pin >= NUM_DIGITAL_PINS) return ST_BAD_PIN;
    if (reservedPin(pin)) return ST_RESERVED_PIN;
    if (used[pin >> 3] & (1 << (pin & 7))) return ST_PIN_TWICE;
    used[pin >> 3] |= 1 << (pin & 7);
  }
  *bad = 0xFF;
  releasePins();
  nDirect = nd;
  for (uint8_t i = 0; i < nd; i++) {
    dPin[i] = p[1 + 2 * i];
    dLow[i] = p[2 + 2 * i] & 1;
    digitalWrite(dPin[i], dLow[i] ? HIGH : LOW); // off before it drives
    pinMode(dPin[i], OUTPUT);
    digitalWrite(dPin[i], dLow[i] ? HIGH : LOW);
  }
  nMax = nm;
  memset(maxRows, 0, sizeof maxRows);
  memset(maxShown, 0, sizeof maxShown);
  if (nm) {
    maxDin = m[1];
    maxClk = m[2];
    maxCs = m[3];
    maxIntensity = m[4] > 15 ? 15 : m[4];
    pinMode(maxDin, OUTPUT);
    pinMode(maxClk, OUTPUT);
    pinMode(maxCs, OUTPUT);
    digitalWrite(maxCs, HIGH);
    digitalWrite(maxClk, LOW);
    maxInit();
  }
  lit = false;
  return ST_OK;
}

static void applyFrame(const uint8_t *p, uint8_t n) {
  uint16_t t = totalOutputs();
  bool any = false;
  for (uint16_t i = 0; i < t; i++) {
    bool on = (i >> 3) < n && (p[i >> 3] & (1 << (i & 7)));
    any |= on;
    setOutput(i, on);
  }
  maxFlush();
  lit = any;
  lastFrame = millis();
  frames++;
}

// ---- receiving ------------------------------------------------------------

static uint8_t rxState, rxType, rxLen, rxPos, rxCrc;
static uint8_t rxBuf[255];
static uint32_t rxLast;

static void handle(uint8_t type, const uint8_t *p, uint8_t n) {
  uint8_t r[6];
  switch (type) {
    case T_HELLO:
      sendHello();
      break;
    case T_CONFIG: {
      uint8_t bad;
      uint8_t st = applyConfig(p, n, &bad);
      uint16_t t = totalOutputs();
      r[0] = st; r[1] = bad; r[2] = t & 0xFF; r[3] = t >> 8;
      send(T_CONFIG | T_REPLY, r, 4);
      break;
    }
    case T_FRAME:
      applyFrame(p, n);
      break;
    case T_TEST: {
      if (n != 2) {
        r[0] = ERR_LENGTH; r[1] = type;
        send(T_ERROR, r, 2);
        break;
      }
      uint16_t i = p[0] | (uint16_t)p[1] << 8;
      uint16_t t = totalOutputs();
      if (i == 0xFFFF) {
        allOutputs(true);
      } else {
        allOutputs(false);
        if (i < t) {
          setOutput(i, true);
          maxFlush();
          lit = true;
        }
      }
      lastFrame = millis();
      r[0] = (i == 0xFFFF || i == 0xFFFE || i < t) ? ST_OK : ST_BAD_PIN;
      send(T_TEST | T_REPLY, r, 1);
      break;
    }
    case T_PING: {
      uint16_t up = millis() / 1000;
      r[0] = frames & 0xFF; r[1] = frames >> 8;
      r[2] = crcErrors & 0xFF; r[3] = crcErrors >> 8;
      r[4] = up & 0xFF; r[5] = up >> 8;
      send(T_PING | T_REPLY, r, 6);
      break;
    }
    case T_NEWID:
      newSerialId();
      sendHello();
      break;
    default:
      r[0] = ERR_TYPE; r[1] = type;
      send(T_ERROR, r, 2);
  }
}

static void receive(uint8_t b) {
  uint32_t now = millis();
  if (rxState != 0 && now - rxLast > BYTE_GAP_MS) rxState = 0; // half a message: drop it
  rxLast = now;
  switch (rxState) {
    case 0:
      if (b == SOF) rxState = 1;
      break;
    case 1:
      if (b < T_HELLO || b > T_NEWID) { // not a message: a SOF in noise
        rxState = (b == SOF) ? 1 : 0;
        break;
      }
      rxType = b;
      rxCrc = crc8(0, b);
      rxState = 2;
      break;
    case 2:
      rxLen = b;
      rxPos = 0;
      rxCrc = crc8(rxCrc, b);
      rxState = rxLen ? 3 : 4;
      break;
    case 3:
      rxBuf[rxPos++] = b;
      rxCrc = crc8(rxCrc, b);
      if (rxPos == rxLen) rxState = 4;
      break;
    case 4:
      rxState = 0;
      if (b == rxCrc) {
        handle(rxType, rxBuf, rxLen);
      } else {
        crcErrors++;
        uint8_t r[2] = {ERR_CRC, rxType};
        send(T_ERROR, r, 2);
      }
      break;
  }
}

void setup() {
  Serial.begin(115200);
  loadSerialId();
  sendHello(); // Uno / Nano / Mega reset when the port opens: Glass Forge waits for this
}

void loop() {
  while (Serial.available() > 0) receive((uint8_t)Serial.read());
  uint32_t now = millis();
  if (lit && now - lastFrame > WATCHDOG_MS) allOutputs(false);
  if (nMax && now - lastMaxInit > 2000) maxInit(); // a glitch on the wires: the chain is set again
}
