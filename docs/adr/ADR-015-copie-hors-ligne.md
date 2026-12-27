# ADR-015 : hors ligne, une copie entière

## Statut

Acceptée, pas encore construite.

## Contexte

On veut consulter et saisir une dépense sans réseau. Synchroniser des changements un à un est délicat :
suppressions, droits retirés, base restaurée.

## Décision

L'appareil gardera une copie récente, remplacée d'un bloc, et une file d'ajouts à envoyer. Il ne
fusionnera jamais rien : le serveur fait autorité. Hors ligne, seuls les dépenses et les revenus pourront
s'ajouter.

## Conséquences

- Bien : une suppression, un droit retiré ou une restauration ne demandent aucun traitement particulier.
- Moins bien : plus de trafic pour une grosse famille ; les virements et les modifications attendent le
  réseau.

## Alternatives écartées

- Un flux de changements avec curseur : à ajouter derrière la même route si le trafic l'exige.
- Une base synchronisée dans les deux sens : des conflits à arbitrer.
