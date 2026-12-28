# ADR-023 : une attente n'est pas une créance, et n'est pas une opération

## Statut

Acceptée.

## Contexte

Une assurance ou un employeur doit rembourser une dépense. Il faut la suivre jusqu'à l'arrivée de l'argent.
Un compte « Assurance » demanderait un virement à saisir par facture ; une étiquette ne sait pas compter.

## Décision

Une attente est posée sur la dépense : un montant, et qui rembourse. Elle n'entre dans aucun solde ni aucun
total des comptes. Elle ne tient à la dépense, et aux entrées qui la paient, que par leur identifiant. Ce qui
est reçu et ce qui reste se calculent à la lecture, sur ce que la personne lit.

## Conséquences

- Bien : supprimer, corriger ou défaire une opération n'a rien à réparer.
- Bien : qui lit la dépense mais pas le compte du remboursement voit l'attente encore ouverte, et aucun refus
  ne lui dit le contraire.
- Moins bien : deux personnes qui ne voient pas les mêmes comptes peuvent lire des restes différents, et
  relier chacune un remboursement. Qui voit les deux ne compte jamais plus que le montant attendu.
- Annuler une attente garde ses liens sans les montrer : la redemander les retrouve.

## Alternatives écartées

- Un compte en créance.
- Une étiquette sur l'opération.
