# ADR-004 : chaque côté d'un virement est équilibré seul

## Statut

Acceptée.

## Contexte

Un virement peut partir d'un compte privé et arriver sur un compte partagé. Les deux relevés arrivent
dans n'importe quel ordre.

## Décision

Une opération appartient à un seul compte, et la somme de ses lignes égale son montant. Un virement est
deux opérations, une par compte, liées par un identifiant commun. Il n'y a pas de table des virements.

## Conséquences

- Bien : rien de commun aux deux côtés ne porte d'information privée ; chaque côté a ses dates, sa note et
  son état ; un côté peut exister avant l'autre.
- Moins bien : la base doit vérifier la cohérence des deux côtés à part ; une modification refusée à cause
  du côté caché reçoit un message général.

## Alternatives écartées

- Un événement unique équilibré sur les deux comptes : il faudrait le montrer à qui ne voit qu'un côté.
- Deux saisies sans lien : la somme compterait comme dépense puis comme revenu.
