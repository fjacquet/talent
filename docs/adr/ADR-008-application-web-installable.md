# ADR-008 : application web installable

## Statut

Acceptée.

## Contexte

La même application doit servir sur téléphone et sur ordinateur, sans compte développeur chez Apple ni
chez Google.

## Décision

Une application web installée depuis le navigateur. Elle propose ses mises à jour et ne les impose
jamais, pour ne pas interrompre une saisie.

## Conséquences

- Bien : un seul code ; aucune validation d'un magasin ; l'hébergeur décide des versions.
- Moins bien : installation moins évidente, surtout sur iPhone ; pas d'envoi en arrière-plan sur iOS ; le
  système peut effacer les données d'un site ; une ancienne version reste tant qu'on n'a pas mis à jour.

## Alternatives écartées

- Des applications natives : plusieurs codes à maintenir.
- Une enveloppe native autour du web : les comptes développeurs restent nécessaires.
