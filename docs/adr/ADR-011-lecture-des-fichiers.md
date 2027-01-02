# ADR-011 : la lecture des fichiers bancaires est dans Talent

## Statut

Remplacée par l'[ADR-037](ADR-037-lecture-partagee.md) : les lecteurs sont dans une bibliothèque partagée avec camt-csv. La règle, ne
jamais deviner une valeur, vaut toujours.

## Contexte

Il faut lire camt.053, des exports CSV propres à certains services et des CSV quelconques.
[camt-csv](https://fjacquet.github.io/camt-csv/) lit déjà des formats proches, en ligne de commande.

## Décision

Le paquet Go `statement`, dans ce dépôt, lit les fichiers. Il ne devine jamais une valeur : un montant,
une date ou une devise illisible rejette la ligne, avec sa raison. Un CSV inconnu demande de désigner ses
colonnes, et le choix est retenu.

## Conséquences

- Bien : l'import marche depuis un téléphone ; les soldes et références de la banque sont gardés ; Talent
  fixe lui-même ses limites de taille.
- Moins bien : les lecteurs existent à deux endroits et évoluent séparément.

## Alternatives écartées

- Dépendre de camt-csv comme bibliothèque : ses choix sont ceux d'un convertisseur.
- Convertir sur l'ordinateur puis importer un CSV : impossible depuis un téléphone, et des informations se
  perdent.
