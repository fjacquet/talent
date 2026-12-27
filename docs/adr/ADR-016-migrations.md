# ADR-016 : une migration appliquée ne change plus

## Statut

Acceptée.

## Contexte

Les migrations sont embarquées dans le binaire. La base retient leur numéro, pas leur contenu.

## Décision

Une migration appliquée à une base réelle n'est plus modifiée : toute correction est une nouvelle
migration, avec un nouveau numéro.

## Conséquences

- Bien : toutes les bases arrivent au même schéma par le même chemin.
- Moins bien : les erreurs restent dans l'histoire ; revenir à l'image précédente ne défait pas le schéma,
  il faut alors restaurer la sauvegarde.

## Alternatives écartées

- Corriger la migration en place : les bases déjà migrées ne le verraient jamais.
- Des migrations descendantes : rarement essayées, donc peu sûres le jour venu.
