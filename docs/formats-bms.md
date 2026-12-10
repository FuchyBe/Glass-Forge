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

## Axes : User\Config\axismapping.dat (décodé le 02/12/2026 sur le fichier de Fabian)

- 504 octets. En-tête 24 octets : int32 n° du périphérique de vol principal,
  GUID 16 octets de ce périphérique, int32 nombre de périphériques.
- Puis 30 enregistrements de 16 octets (int32 ×4) : périphérique (-1 = aucun),
  numéro d'axe du périphérique, zone morte, saturation (-1 = aucune).
- N° de périphérique = rang dans DeviceSorting.txt + 2 (même décalage que
  g_nPOV1DeviceID : la couche POV confirme).
- Ordre des 30 axes BMS : Pitch, Roll, Yaw, Throttle, Throttle_Right,
  Toe_Brake, Toe_Brake_Right, FOV, Trim_Pitch, Trim_Yaw, Trim_Roll,
  Radar_Antenna_Elevation, Range_Knob, Cursor_X, Cursor_Y, COMM_Channel_1,
  COMM_Channel_2, MSL_Volume, Threat_Volume, intercom, AI_vs_IVC,
  HUD_Brightness, FLIR_Brightness, HMS_Brightness, Reticle_Depression,
  Camera_Distance, HSI_Course_Knob, HSI_Heading_Knob, Altimeter_Knob,
  ILS_Volume_Knob (vérifié : chez Fabian, Pitch/Roll = stick 1/0, Yaw et
  freins = TPR, ANT ELEV et RNG = throttle 2/5, molettes ICP = HUD/FLIR/HMS
  brightness et Reticle depression).
- joystick.cal / joystick_tmp.cal : 30 × 24 octets, étalonnage des mêmes axes.

## L'Alternative Launcher de BMS

- Garde par périphérique un `Setup.v100.<nom>__<GUID instance>_.xml` : axes
  (AxisName par axe physique, Invert, Saturation, Deadzone), POV, et les
  affectations DX (DxAssgn, 3 couches). Il régénère à partir de ces fichiers
  `BMS - Auto.key`, `axismapping.dat` et les lignes « LAUNCHER OVERRIDE » de
  Falcon BMS User.cfg (g_nButtonsPerDevice, g_nPOV1DeviceID…).
- Conséquence : chez un utilisateur du launcher, modifier BMS - Auto.key ou
  axismapping.dat à la main est écrasé au lancement suivant.

### Numéro d'axe physique et panneau de chaque axe (capture de Fabian, 02/12/2026)

- Numéro d'axe = ordre DirectInput : 0 X, 1 Y, 2 Z, 3 Rx, 4 Ry, 5 Rz,
  6 Slider 0, 7 Slider 1 (vérifié : throttle Rx = Throttle, Z = ANT ELEV,
  Rz = RNG, Slider 0 = FOV, Slider 1 = Camera Distance ; ICP X = Reticle,
  Y = HUD, Rx = FLIR, Ry = HMS).
- Panneau de chaque axe (pour l'allumer sur la planche) : AUX COMM (2.06) =
  COMM Ch1/Ch2 ; AUDIO 2 (2.13) = Intercom, ILS Vol ; AUDIO 1 (2.14) =
  Missile, Threat ; UHF (2.16) = AI vs IVC ; TQS (2.19) = Throttle,
  Throttle Right, Antenna Elevation, Range Knob, Cursor X/Y ; HMCS (3.03) =
  HMS Brightness ; ICP (4.06) = FLIR Brightness, Reticle Depr ; HUD (5.02) =
  HUD Brightness ; stick (5.11) = Pitch/Roll ; palonnier (6.03) = Yaw, Toe
  Brakes, Trims ; vues (7.01) = FOV, Camera Distance.
- Le throttle porte deux repères (rouge = idle, vert = AB) : les crans
  idle_detent / afterburner_detent de DeviceBindings.

## vJoy et Joystick Gremlin (profil d'un utilisateur, 03/12/2026)

- Le bouton vJoy n (1..128) arrive dans BMS en DX n−1 du rang de vJoy dans
  DeviceSorting (vJoy = GUID produit {BEAD1234-…}, VID 0x1234 PID 0xBEAD).
- Profil Gremlin (`<profile version="9">`) : `devices/device` (device-guid =
  GUID d'instance DirectInput, name = nom produit, label) → `mode` → `axis`,
  `button`, `hat` (id 1-based) → `container` (basic, tempo…) → `action-set`
  (`remap button= vjoy=`, `map-to-keyboard/key scan-code= extended=`).
- `virtual-button` d'un axe : plage [lower-limit, upper-limit] sur −1…1
  (bornes dans n'importe quel ordre) ; direction `above` = appuyé quand
  l'axe, dans la plage, bouge vers le haut ; `below` = vers le bas (à
  l'entrée ou plus tard dans la plage). Vérifié : bouton tourné à fond en bas
  → [−1,−0.9] `below` → SimComm1PowerOff ; HMCS OFF sur [0.85,1] `below`
  marche chez l'utilisateur (le potar redescend un peu en butée).
- `tempo` : action-set 1 = appui court, 2 = appui long, `delay` en secondes,
  `activate-on` press/release.

## FreeJoy (fichiers .cfg du configurateur, firmware 1.7)

Source : FreeJoy-Team/FreeJoy (GPL-3.0), `application/Inc/common_types.h`,
`Src/buttons.c` ; fichiers d'un testeur (firmware 1.7.1 b3, 04/12/2026).

- Fichier INI (CRLF) : `[DeviceUsbConfig]` (FirmwareVersion 1713, DeviceName,
  Vid/Pid en hexa), `[PinsConfig]` (A0…A10, A15, B0, B1, B3…B15, C13…C15 :
  30 broches, dans l'ordre du firmware), `[ShiftRegsConfig_i]` (ShiftType,
  ButtonCnt), `[Axes2bConfig_i]` (ButtonsCount), `[AxesConfig_i]`
  (OutEnabled, SourceMain = index de broche ou -1 aucun, -2 I2C, -3
  encodeur, -4 externe), `[ButtonsConfig_i]` (ButtonPhysicNumber -1 = libre,
  ButtonType, Inverted, ShiftMod, Disabled…).
- Codes de broche : 0 libre, 1 bouton vers GND, 2 vers VCC, 3 ligne de
  matrice, 4 colonne, 5 axe analogique, 6 encodeur rapide, … 19 latch, 20
  data, 28 clock des registres à décalage, 22 LED…
- Numérotation des entrées physiques (ButtonsReadPhysical) : matrice (lignes
  dans l'ordre des broches × colonnes), puis registres à décalage, puis axes
  découpés en boutons, puis broches simples GND/VCC.
- Bouton logique *i* (`ButtonsConfig_i`) = bouton Windows *i* + 1 = DX *i*.
- Lecture directe par HID : rapport de sortie CONFIG_IN (ID 2, numéro de
  paquet), la carte répond par paquets de 62 octets de `dev_config_t` ; le
  firmware suspend les rapports joystick 2 s à chaque requête.

## Cartes « clavier » : SIOC (IOCards + Lo_IOCP) et PoKeys (.pkc)

Établi sur les fichiers du testeur 2 (06/12/2026), code dans `internal/kbd`.

- **Ligne clavier du key file** : `Callback SoundID 0 0xScan Modifs ComboScan ComboModifs Visibilité "desc"` ;
  scan = code DIK ; modificateurs BMS 1 Maj, 2 Ctrl, 4 Alt ; 0xFFFFFFFF = non lié.
- **SIOC** : `Var 0601, Link IOCARD_SW, Input 1 // commentaire` puis `{ IF V0601 = 1 { V0999 = 801 } }`.
  Lo_IOCP tape une touche quand la variable 999 change. Code : octet bas = scan DIK ;
  256 Alt, 512 Ctrl, 1024 Ctrl droit, 32768 Maj, 65536 Maj droit, 131072 répétition.
  Erreurs repérées : affectation d'une autre variable que 999, comparaison au lieu d'affectation.
  `sioc.ini` › `Config_File=` donne le script utilisé (le .ssi compilé ; importer le .txt).
- **PoKeys .pkc** : XML (contient `&#x0;`, à nettoyer avant lecture), tableaux base64 un octet par broche :
  `PinFunctions` (2 entrée, 4 sortie, 8 analogique, 32 entrée déclenchée, 128 inversée),
  `PinKeyMapping` / `PinKeyCode` (usage HID) / `PinKeyModifiers` (octet modificateur HID),
  `TriggeredKeyboard` (touche à l'appui / au relâchement), boutons joystick, encodeurs.
  Les macros ne sont pas dans le fichier (seulement leur nom).
