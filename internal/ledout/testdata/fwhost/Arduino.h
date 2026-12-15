// Host stand-in for the Arduino core: runs the Glass Forge LED firmware on
// the PC for the tests of internal/ledout (fwhost_test.go). Serial = stdin /
// stdout; pin and MAX7219 changes are printed on stderr.
#pragma once
#include <stdint.h>
#include <string.h>
#include <stdio.h>

#define HIGH 1
#define LOW 0
#define INPUT 0
#define OUTPUT 1
#define NUM_DIGITAL_PINS 20
#define A0 14

uint32_t millis();
uint32_t micros();
int analogRead(uint8_t);
void pinMode(uint8_t, uint8_t);
void digitalWrite(uint8_t, uint8_t);

struct HostSerial {
  void begin(unsigned long) {}
  int available();
  int read();
  size_t write(uint8_t b);
};
extern HostSerial Serial;
