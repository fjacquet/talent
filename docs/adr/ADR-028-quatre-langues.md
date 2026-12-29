# ADR-028 : quatre langues, chacune chargée à la demande

## Statut

Acceptée.

## Contexte

L'application existait en français et en anglais. Il lui fallait l'allemand et l'italien, sans alourdir
l'ouverture sur un téléphone ni tenir quatre fois la documentation.

## Décision

L'interface et ce que le serveur écrit (catégories de départ, dossier impôts, export) existent en français,
anglais, allemand et italien. L'allemand et l'italien sont ceux de Suisse : « ss » et jamais « ß », le
vouvoiement, les mots des banques et des impôts, fixés d'abord dans un glossaire
(`web/src/i18n/glossary.md`). La langue est celle choisie sur l'appareil, sinon celle du navigateur, sinon le
français.

Chaque langue est un fichier à part, chargé quand on la demande : le navigateur n'en prend qu'une pour
s'ouvrir, et l'application installée garde les quatre.

Les traductions sont écrites par une IA et relues par une seconde lecture de l'IA. Dans le CSV du dossier
impôts, le titre français de la déclaration vaudoise reste à côté de la traduction, car c'est lui qui figure
sur le formulaire ; à l'écran, seule la traduction est affichée. Le guide en ligne reste en français.

## Conséquences

- Bien : on change de langue sans réseau avec l'application installée.
- Bien : un test compare les textes des langues, et un glossaire garde un mot pour une chose.
- Moins bien : aucune personne de langue allemande ou italienne n'a relu les textes.
- Moins bien : chaque texte nouveau s'écrit quatre fois.
- Moins bien : qui lit l'allemand ou l'italien n'a pas de guide dans sa langue.

## Alternatives écartées

- Traduire le guide : quatre fois plus à tenir à jour.
- Toutes les langues chargées d'un coup : un téléphone téléchargerait trois langues de trop pour s'ouvrir.
