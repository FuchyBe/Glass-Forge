#!/usr/bin/env bash
# Build the Glass Forge LED firmware (firmware/glassforge-led) for every
# supported board and copy the .hex files into internal/ledout/firmware, where
# Glass Forge embeds them (the Flash button of the Outputs page).
#
# Needs avr-gcc (with avr-libc) and the Arduino AVR core sources:
#   AVR_GCC=/path/to/avr-gcc/bin       (default: avr-gcc on the PATH)
#   ARDUINO_CORE=/path/to/ArduinoCore-avr  (git clone -b 1.8.6
#                https://github.com/arduino/ArduinoCore-avr)
#
# Same flags as the Arduino IDE 1.8.6 core (platform.txt). Boards:
#   uno       ATmega328P 16 MHz (Uno, Nano)     -> uno.hex
#   mega      ATmega2560 16 MHz (Mega 2560)     -> mega2560.hex
#   promicro  ATmega32U4 16 MHz (Pro Micro 5 V, Leonardo) -> promicro.hex
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT=$PWD
CORE=${ARDUINO_CORE:?set ARDUINO_CORE to a clone of github.com/arduino/ArduinoCore-avr}
BIN=${AVR_GCC:-$(dirname "$(command -v avr-gcc)")}
OUT=$ROOT/internal/ledout/firmware
SKETCH=$ROOT/firmware/glassforge-led/glassforge-led.ino
mkdir -p "$OUT"

CFLAGS="-c -g -Os -w -std=gnu11 -ffunction-sections -fdata-sections -flto -fno-fat-lto-objects"
CXXFLAGS="-c -g -Os -Wall -std=gnu++11 -fpermissive -fno-exceptions -ffunction-sections -fdata-sections -fno-threadsafe-statics -Wno-error=narrowing -flto"
SFLAGS="-c -g -x assembler-with-cpp -flto"

EXTRA=()
build() { # name mcu variant board (extra defines in EXTRA)
  local name=$1 mcu=$2 variant=$3 board=$4
  local B
  B=$(mktemp -d)
  local defs="-mmcu=$mcu -DF_CPU=16000000L -DARDUINO=10819 -DARDUINO_$board -DARDUINO_ARCH_AVR"
  local inc="-I$CORE/cores/arduino -I$CORE/variants/$variant"
  for f in "$CORE"/cores/arduino/*.c; do
    "$BIN/avr-gcc" $CFLAGS $defs "${EXTRA[@]}" $inc "$f" -o "$B/$(basename "$f").o"
  done
  for f in "$CORE"/cores/arduino/*.cpp; do
    "$BIN/avr-g++" $CXXFLAGS $defs "${EXTRA[@]}" $inc "$f" -o "$B/$(basename "$f").o"
  done
  for f in "$CORE"/cores/arduino/*.S; do
    "$BIN/avr-gcc" $SFLAGS $defs "${EXTRA[@]}" $inc "$f" -o "$B/$(basename "$f").o"
  done
  "$BIN/avr-gcc-ar" rcs "$B/core.a" "$B"/*.o
  "$BIN/avr-g++" $CXXFLAGS $defs "${EXTRA[@]}" $inc -x c++ "$SKETCH" -o "$B/sketch.o"
  "$BIN/avr-gcc" -w -Os -g -flto -fuse-linker-plugin -Wl,--gc-sections -mmcu="$mcu" -o "$B/fw.elf" "$B/sketch.o" "$B/core.a" -lm
  "$BIN/avr-objcopy" -O ihex -R .eeprom "$B/fw.elf" "$OUT/$name.hex"
  "$BIN/avr-size" "$B/fw.elf" | tail -1 | awk -v n="$name" '{print n ": flash " $1+$2 " bytes, RAM " $2+$3 " bytes"}'
  rm -rf "$B"
}

build uno atmega328p standard AVR_UNO
build mega2560 atmega2560 mega AVR_MEGA2560
EXTRA=(-DUSB_VID=0x1b4f -DUSB_PID=0x9206 '-DUSB_MANUFACTURER="Glass Forge"' '-DUSB_PRODUCT="Glass Forge LED"')
build promicro atmega32u4 leonardo AVR_LEONARDO
echo "firmware built in $OUT"
