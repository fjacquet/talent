# ADR-015 : hors ligne, une copie entière

## Statut

Acceptée et construite.

## Contexte

On veut consulter et saisir une dépense sans réseau. Synchroniser des changements un à un est délicat :
suppressions, droits retirés, base restaurée.

## Décision

L'appareil garde une copie récente, remplacée d'un bloc, et une file d'ajouts à envoyer. Il ne
fusionne jamais rien : le serveur fait autorité. Hors ligne, seuls les dépenses et les revenus peuvent
s'ajouter.

La copie est redemandée après chaque écriture de l'appareil, une demande à la fois, et une réponse plus
ancienne ne remplace jamais une plus récente. La file n'est modifiée qu'un ajout à la fois, selon sa
version : un envoi en cours ne peut ni être modifié ni effacé, et une réponse ne vaut que pour la version
envoyée. Chaque envoi nomme son auteur : sous la session d'une autre personne, rien n'est écrit.

Seule l'application installée garde la copie et la file ; dans un onglet du navigateur, rien n'est écrit
ni lu. La copie est effacée après trente jours sans contact.

## Conséquences

- Bien : une suppression, un droit retiré ou une restauration ne demandent aucun traitement particulier.
- Moins bien : plus de trafic pour une grosse famille ; les virements et les modifications attendent le
  réseau.

## Alternatives écartées

- Un flux de changements avec curseur : à ajouter derrière la même route si le trafic l'exige.
- Une base synchronisée dans les deux sens : des conflits à arbitrer.
