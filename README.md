# Glass Forge

Visual setup and troubleshooting for Falcon BMS cockpit builders.
Part of the BMS Glass family (Fuchs-Be).

**Status: 0.1.0-alpha.1 — step 1, the troubleshoot report.**

Run `Glass-Forge.exe`: it finds Falcon BMS, opens a page in your browser and
checks your key file against your devices (`DeviceSorting.txt`), your BMS
settings and the list of BMS commands:

- switches with a position that has no command;
- toggle commands mapped to latching switches (cockpit and BMS drift apart);
- buttons mapped to two commands, unknown commands;
- DX numbers pointing to a missing device, shift layer overlapping devices;
- devices BMS cannot tell apart.

Nothing is written to your BMS install in this version.

Cockpit renderings: Martin "Pegasus" Schmitt — xflight.de, read from your
BMS install, never redistributed.

## License

Glass Forge is free for life and free software: GNU General Public License
v3 (GPL-3.0), see [LICENSE](LICENSE).
