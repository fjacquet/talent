# ADR-014 : logos sans service tiers

## Statut

Acceptée.

## Contexte

Un logo aide à lire une liste. Les services qui en fournissent apprendraient les noms des commerçants et
des banques d'une famille.

## Décision

Aucun service de logos ni moteur de recherche. Le serveur visite lui-même un site nommé : celui que la
personne saisit, ou celui de la banque reconnue, proposé à la création du compte et que l'on peut effacer.
On peut aussi envoyer une image. Le serveur la redessine en petit PNG et la garde.

## Conséquences

- Bien : aucun intermédiaire ne reçoit la liste des noms.
- Moins bien : il faut connaître l'adresse du site ; certains sites ne donnent rien.
- Le site visité voit l'adresse du serveur. Comme l'adresse est choisie par la personne, la recherche
  n'accepte que des adresses publiques en HTTPS, limite la taille et le nombre de recherches.

## Alternatives écartées

- Un service de logos : il apprend les noms.
- Des logos de marques livrés avec Talent : ils ne nous appartiennent pas.
