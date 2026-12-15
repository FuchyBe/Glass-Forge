// Host harness of the Glass Forge LED firmware (see Arduino.h).
#include "Arduino.h"
#include <chrono>
#include <fcntl.h>
#include <unistd.h>
#include <stdlib.h>

static auto t0 = std::chrono::steady_clock::now();
uint32_t millis() { return (uint32_t)std::chrono::duration_cast<std::chrono::milliseconds>(std::chrono::steady_clock::now() - t0).count(); }
uint32_t micros() { return (uint32_t)std::chrono::duration_cast<std::chrono::microseconds>(std::chrono::steady_clock::now() - t0).count(); }
int analogRead(uint8_t p) { return rand() & 1023; }

static uint8_t eeprom[1024];
uint8_t eeprom_read_byte(const uint8_t *a) { return eeprom[(uintptr_t)a & 1023]; }
void eeprom_update_byte(uint8_t *a, uint8_t v) { eeprom[(uintptr_t)a & 1023] = v; }

static uint8_t mode[NUM_DIGITAL_PINS], level[NUM_DIGITAL_PINS];
// MAX7219 chain decoding: the firmware's DIN/CLK/CS pins are learned from
// the first pin set to OUTPUT after "MAXPINS" is known: the harness reads
// them from the environment (MAX_DIN, MAX_CLK, MAX_CS).
static int pDin = -1, pClk = -1, pCs = -1;
static uint64_t shiftReg;
static int shifted;
static uint8_t rows[4][8];

void pinMode(uint8_t p, uint8_t m) {
  if (p >= NUM_DIGITAL_PINS) { fprintf(stderr, "BADPIN %d\n", p); return; }
  mode[p] = m;
  fprintf(stderr, "MODE %d %d\n", p, m);
  if (m == OUTPUT && p != pDin && p != pClk && p != pCs) fprintf(stderr, "PIN %d %d\n", p, level[p]);
}

static void latch() {
  // the most recent 16 bits are for device 0 (nearest to the Arduino)
  int n = shifted / 16;
  for (int d = 0; d < n && d < 4; d++) {
    uint16_t w = (uint16_t)(shiftReg >> (16 * d));
    uint8_t reg = w >> 8, val = w & 0xFF;
    if (reg >= 1 && reg <= 8 && rows[d][reg - 1] != val) {
      rows[d][reg - 1] = val;
      fprintf(stderr, "MAX %d %d %d\n", d, reg - 1, val);
    }
  }
  shiftReg = 0;
  shifted = 0;
}

void digitalWrite(uint8_t p, uint8_t v) {
  if (p >= NUM_DIGITAL_PINS) return;
  uint8_t old = level[p];
  level[p] = v ? 1 : 0;
  if (p == pClk && !old && level[p]) { shiftReg = (shiftReg << 1) | level[pDin]; shifted++; }
  if (p == pCs && !old && level[p]) latch();
  if (p == pCs && old && !level[p]) { shiftReg = 0; shifted = 0; }
  if (p != pDin && p != pClk && p != pCs && mode[p] == OUTPUT && old != level[p]) fprintf(stderr, "PIN %d %d\n", p, level[p]);
}

HostSerial Serial;
static int peeked = -1;
int HostSerial::available() {
  if (peeked >= 0) return 1;
  uint8_t b;
  ssize_t n = ::read(0, &b, 1);
  if (n == 1) { peeked = b; return 1; }
  if (n == 0) exit(0); // stdin closed: the port is closed
  return 0;
}
int HostSerial::read() {
  if (!available()) return -1;
  int b = peeked;
  peeked = -1;
  return b;
}
size_t HostSerial::write(uint8_t b) {
  ::write(1, &b, 1);
  return 1;
}

void setup();
void loop();

int main() {
  fcntl(0, F_SETFL, fcntl(0, F_GETFL) | O_NONBLOCK);
  if (getenv("MAX_DIN")) { pDin = atoi(getenv("MAX_DIN")); pClk = atoi(getenv("MAX_CLK")); pCs = atoi(getenv("MAX_CS")); }
  if (getenv("EEPROM_SERIAL")) { // a board already used: keeps its id
    eeprom[0] = 'G'; eeprom[1] = 'F';
    for (int k = 0; k < 8; k++) eeprom[2 + k] = 0x10 + k;
  }
  setup();
  for (;;) {
    loop();
    usleep(200);
  }
}
