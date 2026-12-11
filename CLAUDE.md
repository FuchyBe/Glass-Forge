# Glass Forge — consignes pour Claude

Appli visuelle pour les cockpit builders de Falcon BMS : attribution des
interrupteurs sur les planches de cockpit, troubleshoot, écrans (RTT,
instruments, remplacement de Helios), sorties (jauges, voyants, DED, CMDS).
Même famille que BMS Glass (`FuchyBe/BMS-CPD`) : Go + page web locale.

## Phases (validées par Fabian le 02/12/2026)

1. **Entrées** : planches découpées en panneaux, apprentissage des
   interrupteurs, export du .key, troubleshoot, mémoire des panneaux
   physiques par identifiant unique, sauvegarde dans un dossier synchronisé.
2. **Écrans** : éditeur multi-écrans, RTT (Glass Forge devient seul
   propriétaire de `RTTClient.ini`), RWR détachable repris de Glass,
   instruments (vectoriels par défaut, option « skin BMS »), panneaux
   tactiles. Le CPD reste à BMS Glass : Glass Forge l'**accueille sans
   l'absorber** (voie A, Fabian 11/12/2026) — il peut afficher la page CPD /
   PAD servie par BMS Glass dans une de ses fenêtres sans focus, sans en
   reprendre le code.
3. **Sorties** : jauges (X27.168), voyants (MAX7219), DED et CMDS (OLED
   SSD1322 256 × 64), firmware fourni et flashé par l'appli.

## Règles

- **Glass Forge est gratuit à vie**, sous licence **GPL-3.0** (`LICENSE`),
  décisions de Fabian du 03/12/2026. Du code repris d'un projet GPL garde
  la mention de son origine.

- **Jamais automatique** : tout push sur `main` et toute publication restent
  soumis à l'accord explicite de Fabian. Le travail se fait sur des branches.
  **`main` = la version publiée** (Fabian, 10/12 et 11/12/2026) : dès qu'une
  version est publiée avec son accord, la branche publiée est fusionnée dans
  `main` (PR puis fusion) sans redemander.
- **Vérifier chaque beta avant l'envoi** : lancer l'appli et dérouler
  soi-même les procédures annoncées. Les erreurs coûtent du temps à Fabian.
- Interface de l'appli en anglais (i18n FR/EN prévue). Échanges avec Fabian
  en français.
- Rien de BMS n'est redistribué : planches xflight (crédit « Martin
  "Pegasus" Schmitt — xflight.de » affiché), textures, fichiers .key et
  listes sont lus dans l'installation de l'utilisateur. `testdata/` (fichiers
  de Fabian et fichiers BMS, pour les tests) reste local : le dépôt est
  public, `testdata/` est dans `.gitignore`.
- Glass Forge n'écrit dans `Falcon BMS User.cfg` qu'au-dessus de la ligne
  `LAUNCHER OVERRIDES BEGIN HERE`, comme Glass.

## Promesse aux testeurs (décision de Fabian, 02/12/2026)

Un testeur garde toujours sa solution actuelle (son .key, Helios…) :
- lecture seule par défaut ; rien n'est écrit sans un bouton **Apply** qui
  montre le changement ;
- le .key de l'utilisateur n'est jamais modifié : Glass Forge écrit
  `Glass Forge.key`, que BMS n'utilise que si l'utilisateur le choisit ;
- tout autre fichier hors de `%APPDATA%\GlassForge` passe par
  `internal/safewrite` (copie datée, Restore, Undo everything) ;
- lecture des cartes jamais exclusive (`internal/hwinput`, RIDEV_INPUTSINK) ;
- rien chez Helios ni chez les autres outils ;
- **jamais d'écriture dans les fichiers de l'Alternative Launcher** (décision
  de Fabian, 02/12/2026) : `Setup.v100.*.xml`, `axismapping.dat`,
  `BMS - Auto.key` et les lignes LAUNCHER OVERRIDE sont lus, jamais écrits.
  Plus tard, une option « sans launcher » (choix explicite du builder,
  Fabian 04/12/2026) laissera Glass Forge gérer axes, .key, User.cfg et
  lancement de BMS, par Apply et safewrite ; par défaut « avec » si des
  fichiers du launcher existent ;
- contrôles virtuels (vJoy, `internal/virt`) : éteints par défaut, jamais de
  prise d'un périphérique vJoy tenu par un autre programme (Gremlin). Un
  pilote tiers (vJoy) est acceptable s'il simplifie la vie (Fabian,
  03/12/2026) ; Glass Forge n'en installe aucun lui-même.

## Versions, profil, logs (depuis l'alpha.2)

- **Profil** (`internal/profile`) : le travail de l'utilisateur, format
  numéroté (`Schema`). Tout changement de format = une migration dans
  `migrations` + un test qui ouvre un profil de la version précédente. Les
  champs inconnus ne sont jamais perdus. Chaque beta est testée sur le profil
  de la précédente avant l'envoi.
- **Réglages** propres au PC : `settings.json` ; logs : `logs\` (10 sessions),
  rapport de debug zip depuis Settings.
- **Mise à jour** : `docs/signature-mises-a-jour.md` (clés propres à Forge,
  `tools/release.sh` prépare, `tools/publish.sh` publie après accord).
- **Manuel** : `web/manual/` (servi par l'appli, bouton Help) et PDF
  imprimé par `tools/manual/pdf.py` à chaque version.

## Agents : modèle et effort selon la tâche

Même table que BMS Glass : recherche simple → haiku/low ; code d'une
fonction d'après un cahier des charges clair → sonnet/high ; code transversal,
Win32, formats BMS inconnus, relecture de sécurité → opus/high ; maquettes →
sonnet/medium. Tâche mécanique : la faire soi-même.

## Formats BMS établis (voir docs/formats-bms.md)

- Ligne DX : `Callback Bouton -1|-2|-4|8 -2(bouton)|-3(POV) 0|0x42(relâché) 0x0 Son`.
- Numérotation : périphérique *i* (ordre de `DeviceSorting.txt`) =
  boutons `i × g_nButtonsPerDevice` …, couche shiftée
  `+ g_nHotasPinkyShiftMagnitude`.
- `DeviceSorting.txt` identifie un **modèle** (GUID produit VID/PID), pas un
  exemplaire : deux cartes identiques sont indiscernables pour BMS.
- Catalogue des commandes = `Complete Callback List.txt` (incomplète) ∪
  `New Key File Functions.txt` ∪ tous les .key ∪ les `3dButtons.dat`.
- `Data\Art\CkptArt\<cockpit>\3dCkpit.dat` : `cockpitmodel N` ;
  `Data\TerrData\Objects\Models\N\Model_0.bml` = en-tête « BML », taille
  décompressée (octets 12-15), puis LZMA (propriétés à l'octet 28) ; le
  contenu décompressé commence par le nombre de textures puis leurs numéros
  (fichiers `Data\TerrData\Objects\KoreaObj_HiRes\<n>.dds`).
