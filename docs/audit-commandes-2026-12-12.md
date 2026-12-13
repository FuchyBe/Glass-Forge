# Audit des commandes BMS des planches de cockpit — 12/12/2026

Audit en lecture seule de `web/layouts/f16.json` (8 planches F-16) et
`web/layouts/f15c.json` (planche F-15C). Aucun code ni aucune planche n'a été
modifié.

## Résumé

| Cockpit | Contrôles audités | Sans remarque | Erreurs certaines | Doutes à vérifier en vol | Manques |
| --- | --- | --- | --- | --- | --- |
| F-16 (8 planches, 233 familles distinctes + 3 entrées `callbacks`) | 236 | ≈ 194 | 29 | 16 | 11 |
| F-15C (163 familles + 24 entrées `callbacks`) | 187 | ≈ 79 | 75 (dont 45 « unknown » et 24 invisibles) | 33 | 5 |

Les cinq problèmes les plus graves :

1. **F-15C inutilisable avec le .key par défaut.** Avec `BMS - Auto.key` (choisi
   par défaut, `internal/bmsdir/bmsdir.go:100`), **45 des 163 familles de la
   planche F-15C sont « unknown »** : l'appli ne les montre pas comme mappées et ne
   peut pas les apprendre. Dans l'autre sens, avec `BMS - Auto-F15ABCD.key`,
   **35 familles F-16 deviennent « unknown »**. La cause est dans
   `internal/catalog/catalog.go:109`, où le premier .key lu « garde » chaque
   callback : par exemple, `ExtinguishMasterCaution` reste dans
   `EYE: MASTER CAUTION Button` et `MCCP: MASTER CAUTION Button` n'existe jamais.
2. **Les entrées `callbacks` des planches sont ignorées par la page.**
   `web/index.html:703` filtre `x => x.family`, et `cockpit.go:157` saute les
   switches sans famille. Les 3 entrées F-16 (ALT REL `SimPickle`, DRAG CHUTE
   `AFDragChute`, SEAT ADJ `SimSeatUp/Down`) et les 24 entrées F-15C (pavé NCI,
   EMERG JETT, NCTR, BINGO…) ne s'affichent pas et ne s'apprennent pas.
3. **Les positions qui contiennent « HOLD » sont classées comme momentanées**
   (`catalog.go:154`). Le PITCH du pilote automatique F-16 perd ALT HOLD et
   ATT HOLD : il est appris en 6 boutons (Cycle, Step Up…). Le ROLL perd
   ATT HOLD : sur les planches BE, MLU et B30, la position basse ATT HOLD est
   apprise comme **STRG SEL**, donc avec la mauvaise commande.
4. **Les boutons poussoirs sont appris comme des interrupteurs ON/OFF.** C'est
   le cas de TWA POWER, ECM 1 à 5, et CH/FL/O1/O2 sur le panneau EW MLU. Le mode
   « latching » donne ON à l'appui et OFF au relâché : la fonction se coupe dès
   qu'on lâche le bouton.
5. **Familles mélangées entre avions.** `STICK: TRIM Left/Right` reçoit aussi
   `SimF15TrimLeft/Right` (même description dans le .key F-15). La famille a deux
   positions « Roll Left », et le trim est donc appris comme un interrupteur à
   deux positions.

### Méthode et limites

- J'ai rejoué la logique de l'appli (`keyfile` → `catalog` → `switchPositions` /
  `sessionConfig`, `cmd/glassforge/learn.go:88-160`, `resolve` de `cockpit.go`)
  sur les fichiers de `testdata/bms` : 3 .key, `Complete Callback List.txt`,
  `New Key File Functions.txt` et 4 × `3dButtons.dat`.
- J'ai comparé chaque planche visuellement à son image `.tif` / `.png`
  (rectangles superposés).
- Ordre des .key : `BMS - Auto.key` d'abord (défaut). J'ai aussi testé avec le
  .key F-15 et `BMS - Pitbuilder.key` en premier.
- **Seul le cockpit F-16 `F-16AM BAC` (MLU belge) a un `3dButtons.dat`**, chez
  Fabian comme dans `/tmp/fbms` et `/tmp/nbms`. Les planches Block 30/40/50 et
  MLU non belge n'ont donc été comparées qu'à leur image, pas à leur
  3dButtons. Les trois cockpits F-15C (`F-15C`, `F-15C-type`, `F-15C AGRS`) ont
  le même `3dButtons.dat` (même md5).
- Les positions d'une famille ne sont pas écrites dans la planche : elles
  viennent des descriptions du .key vérifié (« PANNEAU: CONTRÔLE - POSITION »).
  Une correction est donc souvent à faire dans l'appli (catalogue, classement)
  plutôt que dans la planche. La colonne « Correction » l'indique.

### Contrôle 1 — orthographe des callbacks

- Les 27 callbacks des entrées `callbacks` (3 F-16 et 24 F-15C) existent tous dans
  le catalogue fusionné. `SimGMeterReset`, `SimF15BingoBug*`, `SimF15ExtCtrl*`,
  `SimF15FCRNctrOn/Off` et `SimF15BitCcResetPress` n'existent que dans le
  3dButtons F-15C.
- Les noms de famille sont tous écrits exactement : les « unknown » viennent du
  catalogue (point 1), pas de fautes d'orthographe.
- Il y a cependant des écarts d'orthographe entre le .key F-15 et le 3dButtons
  F-15 (AAI, PODS, éclairage…, voir doutes F-15C).

---

## F-16

Variantes : `f16a_mlu_be` (base), `f16a_mlu`, `f16c_b50`, `f16c_b50o`,
`f16c_b40` (= b50o), `f16c_b30`, `f16c_b30_gr`, `f16c_b40o`. Sauf mention
contraire, une ligne vaut pour toutes les planches qui contiennent ce contrôle.

### Erreurs certaines

| Panneau | Interrupteur (f16.json) | Position | Callback actuel | Problème | Correction proposée | Confiance |
| --- | --- | --- | --- | --- | --- | --- |
| misc | MISC: PITCH Switch (l. 181, 429, 544, 587, 642) | ALT HOLD / A/P OFF / ATT HOLD | affichage : seulement A/P OFF=`SimRightAPMid` ; apprentissage : Cycle `SimRightAPSwitch`, Step Up/Down `SimRightAPInc/Dec`, ALT HOLD `SimRightAPUp`, A/P OFF, ATT HOLD `SimRightAPDown` (6 boutons) | `classify` range « ALT HOLD » et « ATT HOLD » en Momentary (mot « hold »). L'interrupteur 3 positions (maintenu par aimant) n'a plus qu'une position explicite. | Positions ALT HOLD=`SimRightAPUp`, A/P OFF=`SimRightAPMid`, ATT HOLD=`SimRightAPDown`, en latching. Dans `classify`, ne traiter que les libellés « Hold », « Hold For … » ou « … (hold) » comme momentanés. | haute |
| misc | MISC: ROLL Switch (l. 182, 428, 545, 588, 643) | HDG SEL / ATT HOLD / STRG SEL | HDG SEL=`SimLeftAPUp`, STRG SEL=`SimLeftAPDown` ; ATT HOLD=`SimLeftAPMid` écarté | Même cause. Sur BE, MLU, B30, B30 GR et B40o, l'image montre **HDG SEL / ATT HOLD** : la position basse est apprise comme STRG SEL. Sur B50/B50o/B40, ATT HOLD (centre) manque. | 3 positions HDG SEL / ATT HOLD=`SimLeftAPMid` / STRG SEL. Pour BE/MLU/B30 : HDG SEL / ATT HOLD seulement (il faudrait un choix de positions par planche). | haute |
| stick | STICK: TRIM Left (l. 305) et TRIM Right (l. 306) | Roll Left / Roll Right | `AFAileronTrimLeft` + `SimF15TrimLeft` (deux positions « Roll Left ») ; idem à droite | Le .key F-15 a la même description, donc `SimF15Trim*` entre dans la famille F-16. Deux positions explicites, donc apprentissage latching à 2 positions identiques. | Catalogue : ne pas fusionner les familles de .key d'avions différents, ou ignorer un second callback qui a le même libellé. | haute |
| test | TEST: MAL & IND LTS Button (l. 142) | Hold / Release | affichage : seulement Release=`SimMalIndLightsOFF` | « Release » est classé Explicit. La page montre une seule position, et l'état reste « none » si l'utilisateur a mappé `SimMalIndLights`. L'apprentissage, lui, est correct (Hold + Release). | Classer « Release » en Momentary, ou aligner `switchPositions` sur `sessionConfig`. | haute |
| throttle | TQS: ANT ELEV Knob (l. 299) | Tilt Up / Center / Tilt Down | affichage : seulement Center=`SimRadarElevationCenter` | L'affichage ne correspond pas à l'apprentissage (3 boutons). | Aligner `switchPositions` sur `sessionConfig`. | haute |
| extl | EXT: MASTER Switch (l. 140, 398, 528, 636) | NORM / OFF | seulement Toggle=`SimExtlPower` | Toutes les images montrent un interrupteur 2 positions MASTER NORM/OFF. Avec un toggle, un interrupteur physique à verrou se désynchronise. Le 3D BAC utilise `SimExtlMasterInc/Dec` (`EXT: MASTER Knob`). | Famille **`EXT: MASTER Switch/Knob`** : NORM=`SimExtlMasterNorm`, OFF=`SimExtlMasterOff` (description BMS « Switch/Knob »). | haute (le changement) / moyenne (efficacité en vol de Norm/Off sur le 2 positions) |
| twa | TWA: POWER Button (l. 171, 422, 539, 590) | ON / OFF | On=`SimRwrPowerOn`, Off=`SimRwrPowerOff` (latching) | Bouton poussoir à action alternée. En latching, ON = appui et OFF = relâché (`session.go` : position « RELEASE »), sinon `ErrDuplicateButton`. Le RWR se coupe en lâchant le bouton. Le 3D BAC utilise `SimRwrPower` (p). | Momentaire Toggle=`SimRwrPower`. Il faut une option de planche (par ex. `"use":"toggle"`), car la famille impose les positions explicites. | haute |
| ecm_lc | ECM: Mode 1 à Mode 5 (l. 329-333, 380-384, 626-630) | On / Off | `SimEcmModeNOn/Off` | Ce sont des boutons poussoirs (images MLU, B50, B50o, B40, B40o). Même défaut que TWA POWER. | Toggle `SimEcmModeNToggle` en momentaire. | haute |
| cmds (BE, MLU) | CMDS: CH / FL / O1 / O2 Switch (l. 162-165) | Power ON / OFF | `SimEWSChaffOn/Off`, etc. | Sur le panneau EW MLU, ce sont les boutons « ^ » sous CHAF/FLAR/OTR1/OTR2. Le 3D BAC utilise `SimEWSChaffPower` / `FlarePower` / `O1Power` / `O2Power` (p). Même défaut que TWA POWER. Sur B50 (vrais interrupteurs), ON/OFF est correct. | Pour BE/MLU : Toggle Power (`SimEWS*Power`) en momentaire. | haute |
| cmds (BE, MLU) | CMDS: PRGM Knob (l. 167) | 1-2-3-4 | `SimEWSProgOne`…`Four` | Sur MLU, c'est la bascule « NXT ↑/↓ », pas un rotacteur. Le 3D BAC a `SimEWSProgInc` et `SimEWSProgDec`, deux boutons p. | Step Up=`SimEWSProgInc` / Step Down=`SimEWSProgDec` (option de planche). Garder 1-4 pour B50 et B30 GR. | haute |
| avionics (b50o, b40, b30, b30_gr, b40o) | AVIONICS: GPS Switch (l. 288), DL Switch (l. 289) | — | rects hérités de la base | Sur ces images, la colonne gauche est GPS / DL / **MAP**, plus bas que sur BE/B50. Le rect GPS tombe entre GPS et DL, et le rect DL tombe **sur MAP**. Apprendre DL surligne MAP. | `replaceSwitchesOf: ["avionics"]` dans `f16c_b30` et `f16c_b50o`, avec GPS, DL et **AVIONICS: MAP Switch** (ON=`SimMAPOn` / OFF=`SimMAPOff`) redessinés. | haute |
| mpo | MPO: MANUAL PITCH Switch (l. 91) | OVRD / NORM | apprentissage : Toggle=`SimMPOToggle` + Hold=`SimMPO` (2 boutons « un par position ») | L'interrupteur OVRD est à rappel, avec un seul contact. Les deux callbacks n'ont aucun sens comme deux positions. | Momentaire Hold=`SimMPO` (le 3D BAC clique `SimMPOToggle`). | moyenne |
| intlt | LIGHT: CONSOLES / INST PNL / DED (Primary), CONSOLES / ISNT PNL (Flood) (l. 276-280, 436-440, 557-561) | rotation | Cycle + Step Up + Step Down (3 boutons) | Un encodeur n'a que 2 sorties, mais l'appli demande 3 boutons dont Cycle. Le 3D BAC n'utilise que CW/CCW. | Comme `volumeSteps` : ne garder que Step Up/Down quand ils existent (supprimer Cycle/Toggle). | moyenne |
| misc | `callbacks: ["SimPickle"]` (ALT REL, l. 178 et variantes) | appui | `SimPickle` | Entrée ignorée par la page (`index.html:703`). Le bouton n'est ni visible ni apprenable. | Faire gérer les entrées `callbacks` par la page et l'API, ou créer des familles internes. | haute |
| misc (BE, b30_gr) | `callbacks: ["AFDragChute"]` (l. 176, 582) | appui | `AFDragChute` | Idem. | Idem. | haute |
| seatadj | `callbacks: ["SimSeatUp","SimSeatDown"]` (l. 302) | haut / bas | `SimSeatUp` / `SimSeatDown` | Idem : le SEAT ADJ est invisible. | Idem (bascule momentanée à 2 boutons). | haute |

### Doutes à vérifier en vol

| Panneau | Interrupteur | Position | Callback actuel | Doute | Proposition | Confiance |
| --- | --- | --- | --- | --- | --- | --- |
| iff | AUX: M-4 CODE Switch (l. 118, 389) | ZERO / A-B / HOLD | ZERO=`SimIFFCodeSwitchZero`, HOLD=`SimIFFCodeSwitchHold` (affichage : ZERO seul) | Image B50 : ZERO / A-B / HOLD. Le centre n'a pas de callback, ce qui est normal. L'affichage ne montre que ZERO. | Vérifier si HOLD est à rappel. Afficher les 2 positions. | moyenne |
| eng_jfs | ENG: ENG CONT Switch (l. 93) | PRI / SEC | `SimEngContPri/Sec` | Sur BE et MLU (moteur F100), l'image montre un interrupteur gardé **EEC / OFF / BUC**. BMS n'a que PRI/SEC, et OFF n'a pas de callback. | Vérifier que EEC=PRI et BUC=SEC en vol. | moyenne |
| misc (BE, MLU) | AVTR: AVTR Switch (l. 180) | HUD / OFF / DISPL | ON / AUTO / OFF | Le rect est sur l'interrupteur « HUD – OFF – DISPL » du MISC MLU (le 3D BAC y met `SimAVTRSwitchUp/Down`). Correspondance des positions à confirmer. | Vérifier l'ordre en vol. | moyenne |
| hmd | HMCS: HMSC Knob (l. 169) | OFF / luminosité | ON=`SimHmsOn`, OFF=`SimHmsOff` (latching) ; Brightness Incr/Decr écartés | Même cas que COMM 1/2 (cran OFF + molette). Le choix de Fabian (encodeur Incr/Decr) n'est pas appliqué, car `volumeSteps` ne cherche que « volume ». Le 3D BAC n'utilise que la molette. | Étendre `volumeSteps` à « Brightness Incr/Decr ». Même chose pour `ICP: SYM Wheel` + `ICP: SYM Wheel - HUD Power`. | moyenne |
| audio1/audio2 | AUDIO1: COMM 1 (l. 103) / COMM 2 Knob, AUDIO2: ILS Knob | cran OFF | Power On/Off et ILS On/Off écartés par `volumeSteps` | Conforme à la décision du 06/12. Le cran OFF de ces potentiomètres n'est pas apprenable. | Rien, ou une option « cran OFF » plus tard. | info |
| iff (b50) | AUX: CHANNEL (l. 388) | 3 molettes + X/Y | 9 boutons (6 Cycle, Toggle Band X/Y, Toggle Band X, Toggle Band Y) | Quatre contrôles physiques dans une seule famille. « Toggle Band X » et « Toggle Band Y » sont en fait des positions explicites, mal classées à cause du mot « toggle ». | Séparer en rects par molette et une bascule X/Y (X=`SimXBandAuxComDigit`, Y=`SimYBandAuxComDigit`). | moyenne |
| throttle | TQS: RDR CURSOR (l. 300) | 8 directions + Enable + Zero | 10 positions explicites, en latching | Le curseur est un mini-manche ou un chapeau momentané, avec un appui Enable. Le learning « latching à 10 positions » fonctionne bouton par bouton, mais Cursor Zero n'est pas sur le TQS. | Vérifier avec un vrai chapeau. | basse |
| trim | TRIM: PITCH / ROLL Wheel, YAW Knob (l. 128-130, 407-409) | NOSE UP / NOSE DN, L / R | classés Explicit, en latching | Ce sont des pas de trim, pas des positions. L'option « déjà en première position » n'a pas de sens ici, mais l'apprentissage fonctionne (2 boutons distincts). | Passer en « un bouton par position ». | basse |
| icp | ICP: DRIFT C/O Switch (l. 209) | DRIFT C/O / NORM / WARN RESET | 3 positions latching | WARN RESET est à rappel. Fonctionne si l'interrupteur est ON-OFF-(ON). | Vérifier. | basse |
| twp (BE) | TWP: PRIORITY MODE (l. 183) | — | seul PRIO est mappé | Le panneau BE a 6 boutons (EXP, CRO, PRIO, FLARE PROG, MODE AI, EDS AUTO). Le 3D BAC rend aussi cliquables `SimRWRSetTargetSep` et `SimRWRSetSearch` (3dButtons l. 371, 373), sans qu'on sache sur quels boutons. | Cliquer dans le 3D BAC pour identifier les boutons, puis ajouter TWP: TGT SEP et TWA: SEARCH. | moyenne |
| flt (BE) | — | — | — | Le 3D BAC (« Flight Control - F-16AM BAF ») a DIGITAL BACKUP et MANUAL TF FLYUP (3dButtons l. 41-51). L'image BE montre l'ancien FLCP analogique, sans ces interrupteurs. | Garder l'image comme référence. Le signaler seulement. | basse |
| ecm (BE) | — | — | — | Le 3D BAC a `ECM: OPR Switch` (`SimEcmPowerOn/Off`, l. 152-154, « On Chaff & Flare Panel »). L'image BE montre une plaque ECM vierge. | Localiser dans le 3D, puis ajouter si un interrupteur existe. | moyenne |
| ecm_l / ecm_r (b30) | — | — | aucun | Les nacelles ECM du B30 ont un sélecteur OFF/STBY/…, XMIT 1-2 et RESET. BMS a `ECM: OPR`, `ECM: XMT`, `ECM: BIT`. | Vérifier si BMS pilote ces panneaux, puis mapper OPR/XMT. | moyenne |
| ecm_l / ecm_r (b40o, b30_gr) | — | — | — | Les panneaux hérités de b30 s'appellent « ECM pod control », mais l'image est vierge. | Renommer en plaque vierge, ou `removePanels`. | haute (nommage) |
| cmds (b50o, b40), chaff_rc (b30, b40o) | — | — | aucun | Panneau ALE-40 (ARM/TEST, CHAFF, FLARE, FLARE JETTISON) sans aucun interrupteur. `CMDS: JETT` pourrait servir pour FLARE JETTISON. | Vérifier ce que BMS simule sur ces blocks. | moyenne |
| uhf | UHF: A-3-2-T, Manual Frequency (l. 95-99) | crans | Inc/Dec seulement | BMS a aussi des positions absolues (`SimBupUhfFreq2_0`…`_9`, `SimBupUhfFreq1_2/_3`, `SimBupUhfFreq5_00/25/50/75`). Leurs descriptions n'ont pas de « - », donc pas de famille : un vrai rotacteur à crans ne peut pas les utiliser. | Amélioration (familles internes). | info |

### Manques (commandes BMS sans contrôle dans la planche)

| Panneau | Contrôle | Commandes BMS | Preuve | Nature |
| --- | --- | --- | --- | --- |
| siège (non dessiné) | Levier de sécurité SAFE/ARMED | `SEAT: Safety Lever` : Toggle `SimSeatArm`, Armed `SimSeatOn`, Locked `SimSeatOff` | 3D BAC l. 563-564 | vrai contrôle |
| siège (non dessiné) | Poignée d'éjection | `SEAT: EJECT Handle` : Hold For Eject `SimEject`, No Delay `SimEjectNoDelay` | 3D BAC l. 565-567 (3 points) | vrai contrôle |
| canopy_man / paroi gauche | Poignée de verrouillage verrière (« spider ») | `LEFT WALL: SPIDER` : Toggle `AFCanopyLockToggle`, Lock `AFCanopyLock`, Unlock `AFCanopyUnlock` | 3D BAC l. 249 | vrai contrôle |
| throttle | Cutoff release / ralenti-coupure | `TQS: CUTOFF RELEASE - Idle Detent` (`SimThrottleIdleDetent`, .key Pitbuilder) ; `TQS: Throttle` IDLE / OFF | 3D BAC l. 247 | vrai contrôle |
| throttle | Aérofrein | `TQS: SPD BRAKE Switch` : Open `AFBrakesOut`, Close `AFBrakesIn`, Toggle | .key | vrai contrôle (HOTAS) |
| throttle / paroi | SLAP switch | `SimSlapSwitch` (description sans famille) | 3D BAC l. 248 | vrai contrôle (nécessite les entrées `callbacks`) |
| icp | Cran OFF de la molette SYM | `ICP: SYM Wheel - HUD Power` : On `SimHUDOn`, OFF `SimHUDOff` | .key | vrai contrôle |
| avionics (b50o, b40, b30, b30_gr, b40o) | MAP | `AVIONICS: MAP Switch` : ON `SimMAPOn` / OFF `SimMAPOff` | images | vrai contrôle |
| avionics (BE 3D) | MIDS LVT | `AVIONICS: MIDS Knob` : ZERO / OFF / ON + Step | 3D BAC l. 652 (absent de l'image BE) | à confirmer |
| twp (BE) | TGT SEP, SEARCH | `TWP: TGT SEP`, `TWA: SEARCH Button` | 3D BAC l. 371-373 | à identifier |
| — | Kneeboards | `CKPIT: Left/Right Kneeboard` | 3D BAC « KneePads » | pas un interrupteur, à ignorer |

Le reste du 3D BAC est couvert : les OSB des MFD, l'ICP et les molettes sont
bien dans la planche, et les éclairages CONSOLES (Primary) / INST PNL (Flood)
existent dans le .key mais ne sont pas cliquables en 3D, ce qui est normal. Les
HOTAS (STICK: TMS / DMS / CMS, trigger, NWS, pickle, paddle) n'ont pas de
famille, faute de « - » dans leur description : seuls les TRIM et TQS cités
sont dans la planche.

### Cohérence des variantes

- Le `f16a_mlu_be` de base est cohérent avec le 3D BAC, sauf les points
  ci-dessus (EXT MASTER, CMDS MLU, TWP, ECM, siège).
- `f16a_mlu` remplace `twa` sans y mettre de switch. C'est voulu : panneau LOCK.
- `f16c_b50o` remplace `cmds` sans switch (ALE-40, doute ci-dessus).
- `f16c_b40` = `f16c_b50o` sans aucun changement, mais son image a le panneau
  AVIONICS de type B30 (MAP). C'est le même défaut que b30 et b50o, qui ont tous
  les deux cette image.
- PITCH et ROLL sont bien inversés de côté entre BE/B30 (PITCH à gauche) et B50
  (ROLL à gauche). Les rects suivent les images.
- Aucune famille n'apparaît deux fois dans une planche résolue, et aucun switch
  n'est sur un panneau absent.

---

## F-15C

Une seule planche (`f15c`, sans variante). Les 3 cockpits BMS F-15C ont le même
3dButtons. Le tableau ci-dessous suppose le .key F-15 vérifié (le seul cas où la
planche est presque complète). Avec le .key par défaut, s'ajoutent les 45
« unknown » de l'erreur 1.

### Erreurs certaines

| Panneau | Interrupteur (f15c.json) | Position | Callback actuel | Problème | Correction proposée | Confiance |
| --- | --- | --- | --- | --- | --- | --- |
| (45 contrôles) | MCCP: MASTER CAUTION Button (l. 66), MCCP: CHAN (l. 68), VOL (l. 72), MODE (l. 73), HUD: SYMBOL Wheel (l. 75), HUD: SYMBOL Wheel - HUD Power (l. 76), HUD: DAY/NIGHT (l. 77), HMD: VIDEO CONTROL (l. 78), MPCD: BRT (l. 82), STEER: MODE (l. 85), MIP: HSI HDG / CRS (l. 88-89), MIP: Altimeter (l. 93), HOOK: Switch (l. 97), GEAR: WARN TONE SIL (l. 100), MISC: LDG LIGHT (l. 103), ILS: VOL (l. 106), TCN: Band (l. 108), TCN: MODE SELECTOR (l. 111), FUEL: SLIPWAY ORIDE (l. 122), SEAT: EJECTION CONTROLS Lever (l. 135), ICCP: R2 Knob (l. 168), OXY: Supply Lever (l. 176), ECS: PITOT HEAT / ENG HEAT (l. 177-178), MPCD: OSB-1 à 20 (l. 230-249) | toutes | — (« unknown ») | Avec `BMS - Auto.key` vérifié, ces familles n'existent pas : leurs callbacks sont déjà pris par des familles F-16 (`catalog.go:109`). | Catalogue : permettre à un callback d'appartenir à une famille par .key, puis résoudre les familles de la planche dans le .key de l'avion (F-16 → `BMS - Auto.key`, F-15C → `BMS - Auto-F15ABCD.key`), quel que soit le .key vérifié. | haute |
| ils | AUDIO2: ILS Knob (l. 107) + ILS: VOL Knob (l. 106) | volume | `SimILSUp/Down` deux fois | Un même bouton physique apparaît sous deux familles : le nom F-16 et le nom F-15. | Supprimer `AUDIO2: ILS Knob` de la planche F-15C. | haute |
| tews | TEWS: Left EWWS Switch (l. 211) | TONE / DEFEAT | libellé DEFEAT=`SimF15TEWSEwwsTone`, libellé TONE=`SimF15TEWSEwwsDefeat` | Libellés inversés dans le .key F-15 (l. 581-582). L'image : TONE en haut, DEFEAT en bas. Le 3D : `SimF15TEWSEwwsTone` en clic 1. L'utilisateur apprend « DEFEAT » sur une position qui envoie Tone. | Se fier au nom du callback (TONE=`…Tone`). Il faut une table de corrections de libellés dans l'appli. | haute (incohérence) |
| seat | SEAT: EJECT Handle (l. 134) | tirer | affichage : seulement No Delay=`SimEjectNoDelay` ; apprentissage : 2 boutons (Hold For Eject `SimEject`, No Delay) | « Hold For Eject » est classé Momentary et « No Delay » Explicit. La poignée réelle n'a qu'un geste. `SimEjectNoDelay` n'est pas dans le Complete Callback List et n'est pas cliquable en 3D. | Momentaire Hold For Eject=`SimEject`. No Delay en option. | haute |
| engine | ENG: L / R ENGINE MASTER Switch (l. 185, 187) | ON / OFF | affichage : OFF seul ; apprentissage : Step Up, Step Down, OFF (3 boutons) | La position ON n'existe que dans la famille « Guard » (`…OnGuardClosed` / `…OnGuardOpen`). L'interrupteur gardé est mal décrit par BMS. | ON / OFF latching, avec ON = `SimF15EngineMasterSwitchLeftOnGuardClosed` (à confirmer en vol), ou Step Up/Down seuls. | moyenne |
| nci | famille « NCI: » (l. 220) | 3 | `SimF15NciNumpad3` | Artefact : la description « NCI: - 3 Btn » produit une famille au nom vide (« NCI: », affichée vide après `replace(/^[^:]*:\s*/,'')`). | Entrée `callbacks` comme les 13 autres touches, ou famille interne « NCI: Keypad ». | haute |
| nci, fuel, fuel_qty, nctr, bit, accel, emerg_jett, temp, tews_disp | 24 entrées `callbacks` (l. 79, 84, 87, 94, 118-120, 123, 175, 189, 215-229) | — | pavé NCI (14), BINGO, EXT CTRL ×3, NCTR, BIT CC reset, G-meter reset, EMERG JETT, AIR SOURCE, RWR BRT | Invisibles et non apprenables (`index.html:703`). | Voir F-16. | haute |
| misc | MISC: LDG LIGHT Switch (l. 103) | LDG / OFF / TAXI | Cycle + Step Up + Step Down | Cycle compté comme une position (même défaut que les éclairages F-16). Pas de positions explicites dans le .key F-15 (les explicites `SimLandingLightUp/Mid/Down` sont dans la famille F-16 `GEAR: LIGHTS Switch`). | Positions LANDING / OFF / TAXI via `SimLandingLightUp/Mid/Down`. | moyenne |

### Doutes à vérifier en vol

| Panneau | Interrupteur | Callback actuel (.key) | Callback du 3D F-15C | Doute | Confiance |
| --- | --- | --- | --- | --- | --- |
| aai (l. 158-163) | AAI: MASTER, MODE, CODE ×4 | `SimF15AAIMasterInc`… (absents du Complete Callback List et du 3D) | `SimF15AIFFMasterInc`… (3dButtons l. 40 et suivantes, **présents** dans le Complete Callback List) | Les 6 commandes de la planche sont probablement sans effet dans BMS (faute dans le .key F-15). | haute (à tester) |
| ew (l. 140) | EW: PODS Switch STBY | `SimF15EWPodsStby` (liste + .key) | `SimF15EWPodsStdy` (l. 104) | L'un des deux est une faute. La liste officielle donne raison au .key. | moyenne |
| fuel (l. 121) | FUEL: Dump Switch | Toggle `SimFuelDump` seulement | `SimF15FuelDumpOn` / `SimF15FuelDumpNorm` (l. 149-150) | Interrupteur à verrou + toggle = désynchronisation. Les explicites du 3D seraient meilleurs s'ils marchent. | moyenne |
| misc (l. 102) | MISC: ANTI SKID Switch | Step `SimF15AntiSkidInc/Dec` (hors liste) | `SimF15AntiSkidOn/Off` (l. 162-163) | Interrupteur 3 positions (PULSER / NORM / OFF) d'après l'image. Vérifier lequel répond. | moyenne |
| misc (l. 101) | MISC: INLET Left Switch | `SimF15MiscInletRampRightAuto/Emerg` | aucun | Une famille « Left » avec des callbacks « Right ». L'image montre deux interrupteurs (L et R). Le R n'est pas dans la planche. | moyenne |
| interior (l. 197-204) | LIGHT: LEFT / RIGHT CONSOLES, AUX / FLT / ENG INST, STORM FLOOD | `SimF15LightLeftConsoleInc`… (liste + .key) | `SimF15LightLeftConsoleInstrKnobInc`… (l. 429…) | Deux noms différents. Le .key est dans la liste officielle, le 3D non. | basse |
| nci (l. 190) | NCI: DEST DATA Btn | `SimF15NciDestDataInc/Dec` | `SimF15NciDestInc/Dec` (l. 400-401) | Idem. | basse |
| steer (l. 85) | STEER: MODE Knob | familles F-16 `SimHSI*` : 4 positions ILS/TCN, TCN, NAV, ILS/NAV | `SimHSIModeInc/Dec` | L'image montre 5 crans (TCN/ADF, NAV, ILS NAV, ILS TCN, NAV TCN). La correspondance des crans est à vérifier. | moyenne |
| iff (l. 147) | IFF: M3 CODE Selector - *X | `SimF15IFFM1Digit2Inc/Dec` | idem | Le libellé BMS dit « M3 » alors que c'est le 2e chiffre de M1. Le fonctionnement est correct, le nom affiché est trompeur. | basse |
| cas, ew, iff, cmd, radar | CAS YAW / ROLL / PITCH, EW ICS, IFF MODE 4 ×3 + MASTER, CMD DISP SEL, CMD FLARE, RADAR POWER | Step / Incr / Decr seulement | idem | Ce sont de vrais interrupteurs à verrou que BMS ne pilote que par pas : risque de désynchronisation. Pas de correction possible dans la planche. | info |
| jfs (l. 96) | JFS: JFS Handle | START 1 / START 2 (latching) | `SimF15JfsStart1/2` (p) | La poignée est momentanée. En latching, elle est apprise comme deux positions. | basse |
| fire | FIRE: TEST Switch | Toggle seulement | idem | Interrupteur à rappel, donc un toggle momentané : acceptable. | basse |

### Manques

| Panneau | Contrôle | Commandes BMS | Preuve |
| --- | --- | --- | --- |
| manette (non dessinée) | Sélecteur de volets | `THR: Flap Selector Switch` : Extend `SimF15FlapsExtend`, Retract `SimF15FlapsRetract`, Toggle | 3D l. 145-146 |
| video | HMD Power / BRT | `HMD: Power/BRT Knob` : ON / OFF + Brightness | 3D l. 242 |
| canopy | Verrière | `AFCanopyOpen/Close` (le .key F-15 n'a pas de famille : « CANOPY: Open » sans « - ») | 3D l. 337 |
| seat | Réglage de hauteur | `SimSeatUp` / `SimSeatDown` | 3D l. 351-352 |
| misc | INLET RAMP R | aucun callback « Left » dans le .key | image |

Panneaux sans switch dont l'absence est normale (pas de commande BMS) :
PITCH RATIO, IFF ANT SEL, ICS, ANT, EMERG A/R, KY-58, GND PWR, ECM 1 et 2,
COMPASS. La manette et le manche (THR:/STICK:) n'ont pas de panneau dans la
planche.

---

## Siège éjectable (pour le futur schéma)

Commandes BMS (catalogue fusionné ; « liste » = Complete Callback List) :

| Callback | Description .key F-16 (l.) | Description .key F-15 (l.) | Liste | 3D F-16AM BAC | 3D F-15C | Couvert par une planche |
| --- | --- | --- | --- | --- | --- | --- |
| `SimSeatArm` | SEAT: Safety Lever - Toggle (389) | SEAT: EJECTION CONTROLS Lever - Hold (463), classé Momentary | oui | — | — | non |
| `SimSeatOn` | SEAT: Safety Lever - Armed (390) | SEAT: EJECTION CONTROLS Lever - Armed (464) | oui | l. 563 | l. 353 | F-15C seulement (l. 135), « unknown » avec le .key F-16 |
| `SimSeatOff` | SEAT: Safety Lever - Locked (391) | … - Locked (465) | oui | l. 564 | l. 354 | idem |
| `SimEject` | SEAT: EJECT Handle - Hold For Eject (394) | idem (466) | oui | l. 565-567 (3 points sur la poignée) | l. 355-356 (2 poignées) | F-15C (l. 134, mal appris, voir plus haut) ; F-16 non |
| `SimEjectNoDelay` | SEAT: EJECT Handle - No Delay (395) | idem (467) | **non** | — | — | (dans la famille F-15C) |
| `SimSeatUp` / `SimSeatDown` | SEAT: Move Up / Move Down (392-393), sans famille | idem (461-462) | oui | l. 644-645 | l. 351-352 | F-16 en `callbacks` (invisible) ; F-15C non |

Aucune commande BMS pour : la poignée de parachute manuelle d'urgence (EMC),
l'oxygène de secours (« green ring »), le verrouillage du harnais (inertia
reel), la poignée de largage de verrière du F-16 (panneau `canopy_jett`, vide à
raison) et le kit de survie. Recherche faite sur Seat / Eject / Chute / Harness /
Reel / Canopy / Jett / Oxy dans les 1 645 callbacks connus.

À prévoir pour le schéma :

- **F-16 ACES II** : levier SAFE/ARMED (`SEAT: Safety Lever`, latching
  Armed/Locked) ; poignée d'éjection entre les genoux (momentaire `SimEject`,
  à tenir, plus `SimEjectNoDelay` en option) ; bascule SEAT ADJ (2 boutons
  momentanés `SimSeatUp/Down`, aujourd'hui invisible) ; EMC et oxygène de
  secours en éléments sans commande.
- **F-15C ACES II** : EJECTION CONTROLS safety lever (mêmes callbacks) ; deux
  poignées latérales (`SimEject`) ; réglage de hauteur (`SimSeatUp/Down`, absent
  de la planche).
- Préalables dans l'appli : la prise en charge des entrées `callbacks`, et un
  classement qui fasse de « Hold For Eject » un momentaire et de « No Delay »
  une option.

---

## Causes dans l'appli (pour corriger d'un coup)

1. `internal/catalog/catalog.go:109` : un callback appartient à une seule
   famille, celle du premier .key lu. C'est l'origine des « unknown » F-15C et
   F-16, et du mélange `STICK: TRIM Left/Right`.
2. `catalog.go:152-170` (`classify`) : les mots « hold » et « toggle » sont
   cherchés n'importe où dans le libellé. Les positions ALT HOLD / ATT HOLD
   deviennent momentanées, « Toggle Band X/Y » devient relatif, et « Release »
   n'est pas reconnu.
3. `cmd/glassforge/learn.go:106` (`switchPositions`, affichage) et `:116`
   (`sessionConfig`, apprentissage) ne donnent pas les mêmes positions dès qu'une
   famille n'a qu'une position explicite (PITCH, MAL & IND, ANT ELEV, M-4 CODE,
   EJECT, ENGINE MASTER).
4. `learn.go:88` (`volumeSteps`) ne gère que « Volume Incr/Decr ». Les molettes
   « Brightness Incr/Decr » (HMCS) et les boutons « Cycle + Step Up/Down »
   (éclairages) ne sont pas réduits à 2 boutons.
5. `web/index.html:703` et `cmd/glassforge/cockpit.go:157` : les entrées
   `callbacks` des planches sont ignorées.
6. Pas de moyen, dans la planche, de choisir l'usage d'une famille : poussoir →
   Toggle, bascule → Step, rotacteur → explicites. TWA POWER, ECM 1-5, CMDS MLU
   et PRGM MLU en ont besoin. Proposition : un champ facultatif `"use"`
   (`toggle` | `steps` | `explicit`) ou `"positions"` par switch.

---

## Contrôle après corrections (alpha.15)

Contrôle refait le 12/12/2026 sur la branche `etape-10` après les commits
`a06a1cc` (appli) et `207efdf` (planches, panneau siège). Aucun code ni
aucune planche n'a été modifié.

### Méthode

- L'appli a été compilée et lancée en simulation
  (`/tmp/gfa -sim -no-browser -port 8795 -bms testdata/bms`). Les positions
  ont été lues par `/api/cockpit` pour les 8 planches F-16 et la planche
  F-15C, dans trois cas : `BMS - Auto.key` vérifié (le F-15C lit alors son
  jumeau `BMS - Auto-F15ABCD.key`), le jumeau F-15 vérifié, et
  `BMS - Pitbuilder.key` vérifié.
- Une séance d'apprentissage (`/api/learn`, start puis cancel) a été ouverte
  pour **chaque switch de chaque planche**, soit 1 974 séances. Les positions
  et le mode ont été comparés à ceux de la page.
- L'ancienne version (`035bfa7`) a été compilée et interrogée de la même
  façon, pour comparer chaque switch, avant et après.
- Chaque callback des planches a été cherché dans les 3 .key, le
  `Complete Callback List`, le `New Key File Functions` et les 4
  `3dButtons.dat`.
- Les rects modifiés ont été superposés aux images : GPS/DL/MAP, PITCH/ROLL,
  EXT MASTER, AUX CHANNEL, paroi gauche verrière, TEWS, ENGINE et LDG LIGHT
  du F-15C, et le dessin du siège.
- Deux cas ont été reproduits sur une copie de `testdata/bms` dans `/tmp`,
  avec un .key retouché et un profil d'essai : la purge du garde ENGINE
  MASTER et le ROLL B30.
- `go test` (`cmd/glassforge`, `catalog`, `profile`, `learn`) passe.

### Bilan

| | F-16 | F-15C | Total |
| --- | --- | --- | --- |
| Erreurs certaines de l'audit (lignes des tableaux) | 16 | 8 | 24 |
| Corrigées | 16 | 8 | **24** |
| Non corrigées | 0 | 0 | **0** |
| Problèmes nouveaux (dus aux corrections) | 3 | 1 | **4** |
| Doutes nouveaux (à vérifier) | 1 | 3 | 4 |

Invariants vérifiés sur les 9 planches, avec les 3 .key :

- **0 « unknown »**. Avant : 45 sur le F-15C avec `BMS - Auto.key`.
- Aucun switch deux fois dans une planche résolue, et aucun switch sur un
  panneau absent.
- **Aucun callback inconnu** : les 710 callbacks des planches existent dans
  les fichiers BMS. Les 12 callbacks F-15C qui ne sont que dans le 3dButtons
  (`SimGMeterReset`, `SimF15BingoBug*`, `SimF15ExtCtrl*`, `SimF15FCRNctr*`,
  `SimF15BitCcResetPress`) l'étaient déjà avant.
- **Page = apprentissage** : les 1 974 séances ont les mêmes positions, dans
  le même ordre et dans le même mode que la page.
- Les positions ne dépendent plus du .key vérifié : elles sont identiques
  avec `BMS - Auto.key`, le jumeau F-15 et Pitbuilder. Avec Pitbuilder, qui
  n'a pas de jumeau, le F-15C est lu dans Pitbuilder et ses switches sont
  « none ». C'est normal.
- **Un seul callback se trouve dans deux switches** :
  `SimF15EngineMasterSwitchLeft/RightOnGuardClosed`, partagé par ENGINE
  MASTER Switch (ON) et ENGINE MASTER Guard (Closed). Voir N1.

### Erreurs certaines F-16

| Interrupteur | Ce que l'appli donne maintenant | Verdict |
| --- | --- | --- |
| MISC: PITCH Switch | latching ALT HOLD `SimRightAPUp` / A/P OFF `SimRightAPMid` / ATT HOLD `SimRightAPDown`, sur les 8 planches | corrigé |
| MISC: ROLL Switch | BE, MLU, B30, B30 GR, B40o : latching HDG SEL / ATT HOLD (`SimLeftAPMid`). B50, B50o, B40 : toujours 3 positions HDG SEL / ATT HOLD / STRG SEL, conformes aux images | corrigé, mais nouveau problème N2 |
| STICK: TRIM Left / Right | momentaire, `AFAileronTrimLeft` / `Right` seul (plus de `SimF15Trim*`) | corrigé |
| TEST: MAL & IND LTS Button | momentaire Hold `SimMalIndLights` + Release `SimMalIndLightsOFF`, identique dans la page et l'apprentissage | corrigé |
| TQS: ANT ELEV Knob | 3 boutons Tilt Up / Center / Tilt Down, identiques dans la page et l'apprentissage | corrigé |
| EXT: MASTER | famille `EXT: MASTER Switch/Knob`, latching NORM / OFF, sur les 8 planches (rect contrôlé sur BE et B40o) | corrigé |
| TWA: POWER Button | `use: toggle` : momentaire `SimRwrPower` (BE, B50, B50o, B40, B30, B30 GR, B40o ; MLU n'a pas de TWA) | corrigé |
| ECM: Mode 1 à 5 | `use: toggle` : momentaire `SimEcmModeNToggle` (MLU, B50, B50o, B40, B40o) | corrigé |
| CMDS: CH / FL / O1 / O2 (BE, MLU) | `use: toggle` : momentaire `SimEWS*Power`. B50 et B30 GR restent en latching Power ON / OFF | corrigé (dans la page), mais nouveau problème N3 |
| CMDS: PRGM Knob (BE, MLU) | `use: steps` : 2 boutons `SimEWSProgInc` / `Dec`. B50 et B30 GR gardent 1-2-3-4 | corrigé |
| AVIONICS: GPS / DL (+ MAP) | B50o, B40, B30, B30 GR, B40o : GPS, DL et MAP dessinés sur leurs interrupteurs, sans chevauchement (image contrôlée). MAP latching ON / OFF | corrigé |
| MPO: MANUAL PITCH Switch | momentaire Hold `SimMPO` | corrigé |
| LIGHT: CONSOLES / INST PNL / DED / Flood | 2 boutons Step Up / Step Down, sans Cycle | corrigé |
| `callbacks` SimPickle | visible et apprenable, momentaire « WEAPON RELEASE (Pickle) » | corrigé |
| `callbacks` AFDragChute | visible et apprenable (BE, MLU, B30 GR) | corrigé |
| `callbacks` SEAT ADJ | déplacé sur le panneau « EJECTION SEAT (ACES II) », 2 boutons `SimSeatUp` / `SimSeatDown` | corrigé |

### Erreurs certaines F-15C

| Interrupteur | Ce que l'appli donne maintenant | Verdict |
| --- | --- | --- |
| 45 familles « unknown » avec `BMS - Auto.key` | 0 « unknown ». La planche lit le jumeau F-15, et `MCCP: MASTER CAUTION` = `ExtinguishMasterCaution` | corrigé |
| AUDIO2: ILS Knob en double | retiré. Il ne reste que `ILS: VOL Knob` (`SimILSUp` / `Down`) | corrigé |
| TEWS: Left EWWS Switch | `positions` + `labels` : TONE = `SimF15TEWSEwwsTone` (en haut), DEFEAT = `SimF15TEWSEwwsDefeat`. Conforme à l'image | corrigé (reste D3) |
| SEAT: EJECT Handle | panneau siège : momentaire Hold For Eject `SimEject` seul | corrigé |
| ENG: L / R ENGINE MASTER Switch | latching ON = `…OnGuardClosed` / OFF = `…Off`, libellés ON / OFF | corrigé, mais nouveau problème N1 |
| famille « NCI: » (touche 3) | entrée `callbacks` `SimF15NciNumpad3`, momentaire « 3 Btn » | corrigé |
| 24 entrées `callbacks` | visibles, et une séance d'apprentissage s'ouvre pour chacune | corrigé |
| MISC: LDG LIGHT Switch | latching LANDING / OFF / TAXI (`SimLandingLightUp/Mid/Down`), dans l'ordre de l'image (LDG en haut, O à droite, TAXI en bas) | corrigé (reste D2) |

### Problèmes nouveaux

| # | Où | Problème | Preuve | Correction proposée | Gravité |
| --- | --- | --- | --- | --- | --- |
| N1 | F-15C, ENG: L / R ENGINE MASTER Switch (f15c.json l. 185, 187) et Guard | ON (`…OnGuardClosed`) est aussi le Closed de la famille Guard. Le problème ne vient pas de l'affichage : `hitMap` donne le callback au Guard, listé en premier. Il vient de l'export. `ownKey` (`learn.go:409`) et `MergeAll` (`merge.go:68`) purgent du .key de base **toutes** les lignes d'un callback appris. Si on apprend le Switch, `Glass Forge-F15ABCD.key` perd la ligne du microswitch de garde que le builder avait dans son .key, et l'inverse si on apprend le Guard. La suppression n'apparaît que dans l'aperçu Apply. | Reproduit : .key avec `…LeftOnGuardClosed 300`, Switch appris sur le bouton 301. L'aperçu du jumeau donne `- …OnGuardClosed 300` et `+ …OnGuardClosed 301`. | Appli : ne pas purger les lignes de base d'un callback emprunté à une autre famille par `positions` (ou d'un callback qu'un autre switch de la planche possède). BMS accepte plusieurs lignes DX par callback. Garder ON = `OnGuardClosed` : c'est le bon choix pour un interrupteur sans contact de garde, le cas le plus courant. | moyenne |
| N2 | F-16 BE, MLU, B30, B30 GR, B40o : MISC: ROLL Switch | Le contrôle de Troubleshoot travaille sur la famille du .key, pas sur la planche. Un ROLL mappé exactement comme prévu (HDG SEL + ATT HOLD) donne « ROLL Switch — STRG SEL has no command ». La page reprend ce finding, et le switch passe en **partial** (`cockpit.go:182`), alors que toutes ses positions sont mappées. | Reproduit sur `f16c_b30` (copie du .key sans `SimLeftAPDown`) : status `partial`, finding `switch-incomplete`. | Page : ne pas reprendre un `switch-incomplete` dont les positions manquantes ne sont pas dans le plan de la planche. Troubleshoot : ne pas signaler une position absente de la planche choisie, ou l'expliquer. | moyenne |
| N3 | F-16 BE, MLU : CMDS: CH / FL / O1 / O2 (`use: toggle`) | La page efface le finding `switch-toggle`, mais Troubleshoot affiche encore « CH Switch — toggle command on a button… Use the explicit positions instead: Power ON / Power OFF ». Ce conseil contredit la planche. | Reproduit (`SimEWSChaffPower` sur un bouton) : finding dans `/api/report`, status `mapped` dans la page. | Troubleshoot : ne pas émettre `switch-toggle` quand la planche du cockpit choisi demande `use: toggle` pour cette famille, ou remplacer le conseil. | basse |
| N4 | F-16, paroi gauche : « CANOPY LOCK (spider) » (f16.json l. 302) | C'est une entrée `callbacks` (`CB: AFCanopyLock + AFCanopyUnlock`), alors que la famille `LEFT WALL: SPIDER` existe dans `BMS - Auto.key`. Deux effets : les findings de la famille ne s'affichent pas sur ce switch, et un apprentissage depuis Troubleshoot crée un second identifiant pour le même contrôle. Appris depuis la page, il ne purge pas une ancienne ligne `AFCanopyLockToggle`. | `purgeOf` d'un `CB:` = ses seuls callbacks. | `{"family": "LEFT WALL: SPIDER", "use": "explicit", "labels": {…}}` : mêmes positions LOCK / UNLOCK, et le Toggle est purgé. Le README réserve `callbacks` aux commandes sans famille. | basse |

Les entrées `callbacks` AUX CHANNEL (B50, B50o, B40) appartiennent aussi à la
famille `AUX: CHANNEL`. Ici, c'est voulu : la famille regroupe 4 contrôles
physiques, et seul `callbacks` permet de la découper. L'ordre des molettes
est juste : de bas en haut, gauche / centre / droite / bande, « 106X » sur
l'image.

### Doutes nouveaux (à vérifier)

| # | Où | Doute | Proposition |
| --- | --- | --- | --- |
| D1 | F-16 `canopy_man` : découpage `LEFT WALL: CANOPY` [40, 4300, 95, 98] / spider [145, 4230, 182, 126] | L'image ne montre que la commande manuelle à manivelle (UNLATCH OPEN / CLOSE LATCH). Le rect CANOPY (Open / Stop / Close, verrière électrique) est posé sur la douille hexagonale, qui n'est pas un interrupteur. Le rect spider est sur le bras de la manivelle. Dans le 3D BAC, spider = `AFCanopyLockToggle` (p) et verrière = `AFCanopyInc/Dec`, deux contrôles distincts. Les commandes ne sont pas en cause, seulement l'endroit qu'on surligne. | Vérifier dans le 3D BAC où sont les deux contrôles. Sinon, garder un seul rect par contrôle avec un `name` explicite. |
| D2 | F-15C MISC: LDG LIGHT | Les positions empruntent les callbacks F-16 `SimLandingLightUp/Mid/Down`, absents du .key F-15 et du 3D F-15C (qui utilise `SimLandingLightInc/Dec`). Appris, ils sont écrits dans `Glass Forge-F15ABCD.key`. | Vérifier en vol que le F-15C y répond. Sinon, `use: steps`. |
| D3 | F-15C TEWS: Left EWWS | `labels` ne vaut que pour la page et l'apprentissage. Troubleshoot garde les libellés inversés du .key : « TONE has no command » désigne en fait `…Defeat`. | Faire passer les `labels` de la planche dans les findings, ou les corriger dans une table de l'appli. |
| D4 | Panneau « EJECTION SEAT (ACES II) » sur le F-15C | Les 3 rects tombent sur leurs dessins : poignée, levier, SEAT ADJ. Mais le dessin est celui du siège F-16 : poignée centrale, et cadre « LEFT WALL » aux symboles bleus non cliquables. Le F-15C a deux poignées latérales (2 points `SimEject` dans son 3D) et pas cette paroi. Le texte « INERTIA REEL » est collé au rect SEAT ADJ, on peut les confondre. | Cosmétique : variante F-15C du dessin (sans le cadre LEFT WALL), et décaler « INERTIA REEL » vers le petit levier gris. |

### ENGINE MASTER F-15C : le partage de `…OnGuardClosed` gêne-t-il un builder ?

BMS décrit un seul contrôle à 3 états : OFF, ON garde ouverte, ON garde
fermée. Les deux familles Switch et Guard en sont deux vues. Le 3D F-15C ne
clique d'ailleurs que `…Increase` / `…Decrease`. Le partage d'un callback
est donc inévitable, quel que soit le choix (ON = `OnGuardOpen` partagerait
le Open du Guard).

- **Interrupteur seul**, sans contact de garde (le plus courant) : ON
  `OnGuardClosed` / OFF `Off` fonctionne. BMS montre la garde fermée quand
  l'interrupteur est sur ON, comme dans l'avion. **Aucun problème.**
- **Interrupteur + microswitch de garde, appris tous les deux dans Glass
  Forge** : les deux lignes sont écrites. Au démarrage, quand on passe
  l'interrupteur sur ON garde ouverte, BMS affiche un instant la garde
  fermée, jusqu'à ce qu'on la ferme. C'est un défaut d'affichage, sans
  conséquence.
- **Un des deux vient du .key du builder, l'autre est appris dans Glass
  Forge** : l'export supprime la ligne du premier (N1). Le moteur répond
  toujours, mais le microswitch de garde n'envoie plus Closed, et rien ne le
  signale hors de l'aperçu. **C'est le seul vrai problème**, et il se
  corrige dans l'appli (N1), pas dans la planche.
