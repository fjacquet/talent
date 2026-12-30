# ADR-031 : le grand livre est découpé en packages à couches

## Statut

Acceptée.

## Contexte

Les trois quarts du code Go tenaient dans un seul package, `internal/ledger`, avec des centaines de méthodes sur
un seul `Service`. On ne comprenait pas un domaine sans lire les autres, deux travaux menés en même temps
touchaient les mêmes fichiers, et seule une convention de noms disait qui pouvait appeler quoi.

## Décision

Un domaine par package sous `internal/ledger`, rangés en couches : un package n'importe que ce qui est plus bas
que lui, et un test (`layers_test.go`) lit les imports et refuse le reste. La racine ne garde que
l'assemblage, l'annulation, la fusion et À faire.

- `ledger.Service` a un champ public par domaine, rien d'embarqué : l'appelant nomme le domaine dont il se
  sert. Chaque domaine garde ses dépendances dans des champs privés.
- Un domaine bas qui a besoin d'un calcul d'un domaine haut déclare une petite interface, donnée à son
  constructeur. `ledger.New` la remplit.
- Ce que les domaines partagent (accès à la base, droits, historique) est dans `internal/base`, que Go interdit
  d'importer hors du grand livre. Ce que tout le monde nomme (erreurs, niveaux, dates, langues) est dans `terms`.
- Les tests avec base de données passent par `ledgertest`, qui construit le service entier.

## Conséquences

- Bien : on comprend un domaine en lisant son dossier et ce qu'il importe.
- Bien : le compilateur et le test des couches refusent un lien interdit.
- Bien : les tests de calcul d'un domaine ne dépendent que de son package.
- Moins bien : les tests avec base d'un domaine compilent tous les domaines, et chaque package de tests démarre
  son propre PostgreSQL.
- Moins bien : un domaine peut toujours lire en SQL la table d'un autre, et rien ne le contrôle.
- Moins bien : trois interfaces sont remplies après coup par la racine, parce que le domaine qui les sert est
  construit après celui qui les utilise.

## Alternatives écartées

- Garder un seul package : aucune frontière vérifiable.
- Une tranche par domaine, chacune avec son SQL et ses types : les règles d'argent et de droits auraient été
  recopiées.
- Une façade qui garde l'ancienne interface : elle a servi pendant le découpage, mais laissée en place elle
  redevenait le gros package.
