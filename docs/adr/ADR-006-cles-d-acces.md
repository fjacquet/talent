# ADR-006 : clés d'accès sans mot de passe, codes de secours

## Statut

Acceptée.

## Contexte

L'application est exposée sur Internet et contient des données financières.

## Décision

L'inscription se fait sur invitation. La connexion se fait avec une clé d'accès (WebAuthn), avec
vérification de la personne. Dix codes de secours à usage unique, gardés sous forme d'empreinte,
permettent d'ajouter une nouvelle clé. Sans clé ni code, l'hébergeur émet un lien de récupération.

## Conséquences

- Bien : aucun mot de passe à deviner, réutiliser ou voler par hameçonnage.
- Moins bien : une clé est liée à l'adresse du site, et en changer oblige chacun à en refaire une ; qui
  perd appareils et codes dépend de l'hébergeur, et qui détient son lien devient cette personne.

## Alternatives écartées

- Mot de passe avec second facteur : plus à gérer, et moins sûr face à l'hameçonnage.
- Un fournisseur d'identité externe : un tiers saurait qui se connecte, et quand.
- La récupération par courriel : elle demande un envoi de courrier et vaut ce que vaut la boîte.
