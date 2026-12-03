# Glass Forge — plan

Glass Forge est gratuit à vie (Fabian, 03/12/2026). Le but final : une seule
appli à côté de BMS et de l'Alternative Launcher, qui remplace Gremlin,
Helios, F4ToSerial et BMSAIT. Les testeurs gardent leurs outils actuels tant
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
  configs dans le profil.
- **Ensuite** :
  - FreeJoy : recopier une config sur une carte de remplacement, puis
    modifier la config depuis Glass Forge (Apply, sauvegarde, retour arrière).
    Le firmware reste à l'outil officiel.
  - Encodeurs clavier (I-PAC, X-keys) : détection, conseil du mode manette,
    puis apprentissage clavier.
  - Démarrage automatique (avec Windows ou avec BMS), pour que les contrôles
    virtuels tournent sans y penser.
  - Planche F-15C.

## Phase 2 — Écrans

- Éditeur multi-écrans, RTT (Glass Forge seul propriétaire de
  `RTTClient.ini`), RWR détachable repris de Glass.
- Instruments vectoriels (option « skin BMS »), panneaux tactiles :
  remplacement de Helios.

## Phase 3 — Sorties

- Jauges X27.168, voyants MAX7219, DED et CMDS sur OLED SSD1322, firmware
  fourni et flashé par l'appli.
- Import d'un profil F4ToSerial (broches, courbes de jauges) et des configs
  BMSAIT : on garde le câblage, on reflashe.
- Compatibilité avec le matériel DEDuino (projet archivé en 2023, même écran
  SSD1322).

## Décisions en attente

- **Licence du dépôt** (aucune aujourd'hui) : GPL-3.0 conseillée, pour
  pouvoir reprendre du code FreeJoy, DEDuino ou BMSAIT (souvent GPL) ; MIT
  l'interdirait. À trancher par Fabian avant d'intégrer du code d'un autre
  projet.
