# ADR-003 : vie privée contrôlée deux fois

## Statut

Acceptée.

## Contexte

Les membres d'une famille partagent une application, pas forcément leurs comptes. Un membre ne doit pas
même apprendre qu'un compte privé existe.

## Décision

Chaque droit est vérifié dans Go, puis dans PostgreSQL par des règles ligne par ligne. Toute requête passe
par une transaction qui fixe la personne et la famille. Un objet interdit et un objet absent donnent la
même réponse 404. La construction échoue si une table n'a pas ses règles ; des tests envoient chaque route
avec chaque profil, avec et sans les contrôles Go.

## Conséquences

- Bien : un filtre oublié dans le code ne suffit pas à montrer une donnée privée.
- Moins bien : chaque table et chaque route demandent une règle et un test ; certains messages d'erreur
  restent volontairement vagues.
- Limite : les règles de la base n'arrêtent pas qui pourrait exécuter le SQL de son choix avec le rôle
  de l'application, ni la personne qui héberge le serveur.

## Alternatives écartées

- Les contrôles dans l'application seulement : un oubli suffit.
- Une base ou un schéma par famille : ne règle rien entre membres d'une même famille.
- Le chiffrement de bout en bout : imports, rapports et recherche devraient se faire sur chaque appareil,
  et une clé perdue ferait perdre les données.
