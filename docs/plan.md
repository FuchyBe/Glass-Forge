# Glass Forge — plan

Glass Forge est gratuit à vie (Fabian, 03/12/2026). Objectif final (Fabian,
04/12/2026) : une solution autonome, **BMS + Glass Forge** et rien d'autre
au démarrage. Glass Forge remplace Gremlin, Helios, MFD Extractor, le client
RTT local (affichage direct depuis la mémoire partagée de BMS), F4ToSerial,
BMSAIT, F4ToPokeys, SIOC/LO-IOCP/FAST, DEDuino et les configurateurs de
cartes. Pilotes : des pilotes externes sont acceptables, les nôtres sont
préférés ; la voie retenue est le **firmware Glass Forge** (cartes vues
comme manettes standard : aucun pilote ; crans de potentiomètre, appuis
longs et sorties gérés dans la carte), avec vJoy en secours pour le
matériel du commerce non reflashable. Un pilote signé maison (certificat
EV payant chaque année) n'est envisagé qu'en dernier recours. Alternative Launcher : **option avec ou sans**, au choix du builder (Fabian,
04/12/2026). Avec : Glass Forge lit ses fichiers et n'y écrit jamais. Sans :
Glass Forge gère lui-même les axes (`axismapping.dat`), le choix du .key,
les réglages de `Falcon BMS User.cfg` et le lancement de BMS, toujours par
Apply et `internal/safewrite`. Par défaut « avec » dès que des fichiers du
launcher sont présents ; passer à « sans » se fait explicitement. Les testeurs gardent leurs outils actuels tant
que Glass Forge ne fait pas mieux.

## Publié

- alpha.4 : planche F-16, apprentissage des interrupteurs, `Glass Forge.key`.
- alpha.5 : page Screens (RTT, import Helios en lecture).
- alpha.6 : axes en direct dans Inputs, diagnostic (bruit, course, sauts,
  sens), lecture seule.

## Phase 1 — Entrées

- **alpha.7** (branche `etape-6`, prête dans le code, à tester sur un PC avec
  vJoy) : contrôles virtuels.
  - Import d'un profil Joystick Gremlin, avec la correspondance des cartes
    (automatique par nom, ou Identify en appuyant sur un bouton).
  - Règles sur vJoy et clavier ; contrôle du .key (sorties vJoy que BMS ne
    lit pas) ; suppression des règles obsolètes.
  - En attente : fichiers du pit d'un testeur en configuration « jeu »
    (hubs branchés), pour vérifier la numérotation des axes Gremlin.
- **alpha.7.x** : rotacteur déjà en position au début de l'apprentissage.
  On ne devine jamais parmi les boutons tenus (plusieurs rotacteurs peuvent
  l'être) : l'utilisateur tourne d'un cran ; le bouton relâché sur la même
  carte au même instant que le nouveau bouton enfoncé est la position de
  départ. Les boutons déjà appris ou mappés sont écartés ; plus tard, les
  groupes « radio buttons » de FreeJoy confirment.
- **alpha.8 — cartes FreeJoy, lecture seule** : lire la config de chaque
  carte FreeJoy, afficher sur la planche la broche et le type de chaque
  interrupteur (« broche B12 de SNSR, ON/OFF, inversé »), sauvegarder les
  configs dans le profil. *Fait (04/12/2026)* : par import des fichiers
  `.cfg` du configurateur. La lecture directe sur la carte (rapports HID
  CONFIG_IN) est écartée pour l'instant : le firmware coupe les boutons
  2 s à chaque lecture (gênant en vol) et la structure binaire change
  selon la version du firmware.
- **Ensuite** :
  - FreeJoy : recopier une config sur une carte de remplacement, puis
    modifier la config depuis Glass Forge (Apply, sauvegarde, retour arrière).
    Le firmware reste à l'outil officiel.
  - Encodeurs clavier (I-PAC, X-keys) : détection, conseil du mode manette,
    puis apprentissage clavier.
  - Démarrage automatique (avec Windows ou avec BMS), pour que les contrôles
    virtuels tournent sans y penser.

## Organisation en modules (Fabian, 04/12/2026, après remarque d'un testeur)

Un seul Glass Forge (un moteur, un profil, un propriétaire par fichier), mais
présenté en modules pour ne pas effrayer :
- **Écran d'accueil « What do you want to do? »** : une tuile par module
  (Inputs & cockpit, Axes, Virtual controls, FreeJoy, Screens & instruments,
  Outputs). On n'active que ce qu'on utilise ; Inputs est toujours là. Les
  onglets suivent les modules actifs ; Settings permet d'en ajouter.
- **Même manière de faire partout** : à gauche ce qu'on a, au centre
  l'image, à droite le détail ; Learn ou Import, Preview, Apply.
- **Tâche de fond seulement si nécessaire** : les modules « en vol »
  (virtual controls, écrans et instruments, panneaux tactiles, sorties)
  demandent que Glass Forge tourne pendant le vol (icône près de l'horloge,
  démarrage avec Windows ou avec BMS, au choix). Les modules de réglage
  (apprentissage, key file, troubleshoot, FreeJoy) n'en ont pas besoin : BMS
  lit les cartes lui-même, on ferme Glass Forge après.

## Phase 2 — Écrans

- Éditeur multi-écrans, RTT (Glass Forge seul propriétaire de
  `RTTClient.ini`), RWR détachable repris de Glass.
- **Cible : les cockpit builders** (Fabian, 10/12/2026). Plus de planche
  de bord complète sur un seul écran : la planche F-15C 17" est abandonnée
  (maquette gardée pour mémoire : https://claude.ai/artifact/9MWXhbPiXHnDr2XVk9Z6VB).
- Instruments vectoriels (option « skin BMS » plus tard) : remplacement de
  Helios. **Un instrument = une fenêtre sans focus**, placée sur l'écran de
  son choix (souvent un petit LCD derrière la découpe du panneau).
  - alpha.12 : ADI, HSI, badin, altimètre, VVI, AOA, RPM, FTIT, NOZ POS,
    OIL, FUEL QTY, FUEL FLOW, en plus du RWR (`internal/gauges`).
  - ensuite : instruments de secours (SAI, altimètre et badin de secours),
    EPU, HYD, compas, horloge, voyants ; aperçu de la disposition sur les
    écrans (éditeur multi-écrans) ; skin BMS.
- **CPD / PAD de BMS Glass : accueillis, pas absorbés** (voie A, Fabian
  11/12/2026). BMS Glass garde son code (TSD, DLINK, PDC, liaison console,
  escadrille). Glass Forge détecte BMS Glass et propose une fenêtre sans
  focus qui affiche sa page CPD ou PAD (servie par BMS Glass sur le réseau),
  placée comme les autres instruments, sur n'importe quel PC du cockpit.
  Rien n'est écrit chez BMS Glass. Le RWR reste dessiné par Glass Forge
  (code repris de Glass, alpha.10).
- **Touches : Glass Forge seul auteur** (Fabian, 11/12/2026, alpha.14) :
  Glass Forge lit la liste des commandes de BMS Glass (`GET /api/callbacks`
  f16 / f15), leur donne une touche clavier libre dans `Glass Forge.key` et
  `Glass Forge-F15ABCD.key` (même touche pour une commande commune,
  `internal/keyassign`, porté de BMS Glass). BMS Glass ne fait plus que lire
  le .key actif ; ses boutons Attribuer / Harmoniser sont grisés quand Glass
  Forge est installé (branche `forge-touches` de BMS-CPD, contrat 2.3).
- **Plusieurs PC** (validé par Fabian le 11/12/2026, alpha.13) : pas de
  protocole propre. RTTServer (PC de BMS) et RTTClient (PC d'affichage,
  copie de `Tools\RTTRemote`) ; RTTClient recopie la mémoire partagée
  (`DATA_F4`, `DATA_BMS`, `STRING_STR`), donc les instruments de Glass
  Forge et BMS Glass marchent sur le PC d'affichage. Glass Forge règle
  `RTTClient.ini` (dossier RTTRemote choisi) et `RTTServer.ini` (HOST
  0.0.0.0) par Preview/Apply/safewrite, et trouve les autres copies par une
  balise UDP locale (port 44045, désactivée par défaut, `internal/lan`).
  Plus tard : cartes branchées sur un PC secondaire relayées au PC de BMS.
- Panneaux tactiles pour builders (un bouton à l'écran par commande
  manquante, ICP, etc.) : fenêtre native WS_EX_NOACTIVATE (BMS garde le
  focus), un toucher envoie un bouton vJoy ou une touche ; option pour
  remettre le curseur en place.

## Phase 3 — Sorties

- Jauges X27.168, voyants MAX7219, DED et CMDS sur OLED SSD1322, firmware
  fourni et flashé par l'appli.
- Import d'un profil F4ToSerial (broches, courbes de jauges) et des configs
  BMSAIT : on garde le câblage, on reflashe.
- Compatibilité avec le matériel DEDuino (projet archivé en 2023, même écran
  SSD1322).

## Licence

GPL-3.0 (Fabian, 03/12/2026) : on peut reprendre du code GPL (FreeJoy,
DEDuino, BMSAIT…) en citant sa source ; tout le code de Glass Forge reste
ouvert.

## Ordre de travail (Fabian, 15/12/2026)

- alpha.16 : instruments F-16 de plus (SAI, EPU, HYD, horloge, compas,
  CAUTION, voyants d'alerte, train) et éditeur multi-écrans (onglet Layout).
- alpha.17 (Fabian, 15/12/2026) : indexers AOA et AR/NWS à l'écran ; sorties
  LED (début de la phase 3) : firmware Arduino fourni et flashé, sorties
  directes et MAX7219, attribution à la souris des voyants de BMS aux
  sorties, test du câblage.
- alpha.18 (Fabian, 16/12/2026) : vérification et apprentissage des cartes
  LED : test à la connexion d'une carte neuve (contrôles automatiques, tout
  allumé / tout éteint, diagnostic guidé, ACK ; on peut le passer), plusieurs
  panneaux par carte, apprentissage sortie par sortie (clic = valider, Back,
  sortie inutilisée, saut de puce, Stop, reprise), export / import d'une carte.
- alpha.18b : FreeJoy, recopier une config sur une carte de remplacement et la
  modifier depuis Glass Forge (Preview, Apply, retour arrière) — dès que les
  deux exports des testeurs sont là.
- alpha.19 : imports F4ToPokeys, FAST, MFD Extractor (lecture seule ; fichiers
  d'exemple demandés aux testeurs).
- alpha.20 : option « sans launcher » (axes, .key, User.cfg, lancement de
  BMS, par Apply et safewrite).
- Ensuite : skin BMS, panneaux tactiles builders, instruments F-15C, puis la
  phase 3 (sorties).

