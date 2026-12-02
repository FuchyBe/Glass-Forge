# Formats BMS utilisés par Glass Forge

Relevés sur BMS 4.38.2 (installation de Fabian, 02/12/2026).

## Fichiers .key (User\Config)

- Clavier : `Callback Son 0 Touche Mods TouchesCombo ModsCombo Visibilité "Description"`.
- DX : `Callback NuméroBMS Invocation Type Évènement 0x0 Son ["Description"]`
  - Invocation : `-1` appui et relâché, `-2` appui seul, `-4` relâché seul, `8` défaut de l'UI.
  - Type : `-2` bouton, `-3` POV.
  - Évènement : `0` appui, `0x42` relâché.
- Interrupteur 2 positions sur un seul bouton : `ON n -2 -2 0 0x0` puis `OFF n -2 -2 0x42 0x0`.
- 3 positions sur deux boutons : haut et bas à l'appui, position centrale au relâché de chacun des deux.
- Les descriptions des fichiers BMS suivent « PANNEAU: COMMANDE - POSITION » : Glass Forge s'en sert pour regrouper les positions d'un même interrupteur.

## Numérotation DX

- `g_nButtonsPerDevice` (32 par défaut, 128 chez Fabian) : périphérique *i* = boutons `i × N` à `i × N + N − 1`.
- `g_nHotasPinkyShiftMagnitude` (256 par défaut, 768 chez Fabian) : décalage de la couche shiftée. Doit valoir au moins `nombre de périphériques × N`.
- Ordre des périphériques : `User\Config\DeviceSorting.txt`, une ligne `{GUID} "Nom"` par périphérique.
- `g_nPOVnDeviceID` : rang dans DeviceSorting + 2 (observé chez Fabian, à confirmer en test).

## Catalogue des commandes

`Docs\01 Input Devices\02 Key File Editor\Complete Callback List.txt` (1 509 commandes) est incomplète : il y manque environ 90 commandes F-15 et une trentaine de commandes F-16 (GAIN des MFD, éclairage, ILS ON/OFF…). Glass Forge fusionne cette liste, `New Key File Functions.txt`, tous les .key de User\Config et les `3dButtons.dat` des cockpits.

## Cockpits (Data\Art\CkptArt\<nom>, et Data\Add-On <théâtre>\Art\CkptArt)

- `3dButtons.dat` : `Callback x y z taille son boutonSouris [w|p]`, rangé par panneaux (commentaires `//`). Les lignes à la même position 3D forment une même commande physique.
- `3dCkpit.dat` : `cockpitmodel N` (modèle 3D), disposition RTT (`rttTarget`, `hud`, `ded`, `mfdleft`…), étalonnage des aiguilles (`rpm_needle angle valeur`, `vvi_needle`).

## Textures du cockpit

- `Data\TerrData\Objects\Models\N\Model_0.bml` : `BML\0`, version, taille décompressée (octets 12-15), taille compressée (20-23), puis flux LZMA (propriétés + dictionnaire à l'octet 28, sans taille).
- Décompressé : `uint32 0`, `uint32 n`, puis `n` numéros de textures (`uint32`).
- Textures : `Data\TerrData\Objects\KoreaObj_HiRes\<numéro>.dds` (DXT1/DXT5, 4096²).
- F-16AM BAC (modèle 612) : 8022 = cadrans, 8012 = aiguilles et sphère ADI, 8025/8026 = éclairage de nuit.
