# ADR-013 : catégories et listes dans des fichiers

## Statut

Acceptée.

## Contexte

Les catégories de départ et la liste des banques changent plus souvent que le code, et l'hébergeur peut
vouloir les siennes.

## Décision

La liste de départ est un fichier `categories.yaml`, au format de camt-csv, remplaçable par l'hébergeur
(`TALENT_CATEGORIES_FILE`). Il ne sert qu'à la création d'une famille. La liste des banques est un fichier
généré, livré avec l'interface et lu sur l'appareil. Les noms connus s'importent et s'exportent en YAML.

## Conséquences

- Bien : on change une liste sans toucher au code ; les mêmes fichiers servent à camt-csv.
- Moins bien : un fichier faux empêche le démarrage ; la liste des banques ne change qu'à la livraison.

## Alternatives écartées

- Les listes écrites dans le code.
- Une liste demandée à un service en ligne : voir [ADR-007](ADR-007-aucun-tiers-dans-l-interface.md).
