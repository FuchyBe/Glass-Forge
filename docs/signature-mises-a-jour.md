# Mises à jour de Glass Forge — note opérateur

## Fonctionnement

- L'appli lit `https://github.com/FuchyBe/Glass-Forge/releases/latest/download/beta.json`
  au démarrage (réglage « Check for updates when Glass Forge starts ») ou sur
  « Check now ». 404 = aucune version publiée, pas d'erreur affichée.
- Le manifeste n'est accepté que si `beta.json.sig` (Ed25519, base64) le
  signe **octet pour octet** avec une clé embarquée dans `internal/update`
  (`PublicKey` principale, `BackupPublicKey` de secours). Code repris de BMS
  Glass, clés **propres à Glass Forge** (générées le 02/12/2026).
- L'exe téléchargé est vérifié par SHA-256, puis échangé avec l'exe en cours
  (`Glass-Forge.exe.old`, effacé au démarrage suivant) et relancé sur le
  même port : la page se recharge seule. Profil et réglages ne bougent pas.
- Vérifié de bout en bout le 02/12/2026 (faux serveur local) : mise à jour
  installée et relancée, profil conservé ; manifeste modifié refusé
  (signature) ; mauvais SHA-256 refusé, exe intact.

## Clés

| Clé | Fichier privé | Usage |
| --- | --- | --- |
| principale | `/home/claude/glass-forge-signing.key` | signe chaque version |
| secours | `/home/claude/glass-forge-signing-backup.key` | remise à Fabian pour être gardée hors ligne, puis effacée ici ; ne sert qu'à remplacer la principale |

Jamais dans un dépôt (`.gitignore` : `*signing*.key`). Une version qui change
les clés embarquées doit être signée par une clé que les copies installées
acceptent.

## Publier une version (toujours avec l'accord explicite de Fabian)

1. `VERSION=0.1.0-alpha.2 NOTES="…" tools/release.sh` : build et tests,
   exe + manuel PDF + `beta.json` signé dans `dist/release/v<version>/`,
   `releases/changelog.json` mis à jour (à commiter).
2. Pousser le commit, puis `TAG=v0.1.0-alpha.2 tools/publish.sh` : release
   GitHub normale (pas « pre-release », sinon `latest` ne la voit pas) avec
   les fichiers en pièces jointes.
