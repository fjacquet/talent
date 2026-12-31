# ADR-032 : les comptes Revolut se relient par l'instant

## Statut

Acceptée le 31 décembre 2026, avec la version 0.21.

## Contexte

Revolut donne trois fichiers : les comptes, les titres et la crypto. Le même argent est dans deux d'entre eux, sans
référence commune, parfois dans deux devises. Le fichier de crypto ne dit pas d'où vient l'argent d'un achat, ni si les
frais sont compris dans la valeur. Importés chacun pour soi, ils comptent l'argent deux fois.

## Décision

L'instant relie les deux côtés, à deux secondes près, et à huit entre un compte et des titres : les versements automatiques
vers le Robo-Advisor arrivent six ou sept secondes après la ligne de la banque. Un achat ou une vente de crypto prend le montant de la banque, et
l'import écrit l'autre côté du virement dans le compte de crypto, dont le solde reste à zéro. Sans ligne de banque, l'achat ou
la vente attend : il n'est pas écrit, et le même fichier redonné plus tard le reprend.

## Conséquences

- Bien : un versement de CHF vers USD se relie sans taux ni question, et le coût d'un achat est ce que la banque a pris.
- Bien : des virements quotidiens de même montant ne se confondent plus.
- Moins bien : le fichier des comptes doit venir avant celui de la crypto. Qui n'a que ce dernier ajoute chaque achat à la
  main.
- Moins bien : l'heure des titres, en UTC, est lue comme heure suisse. Un compte tenu dans un autre fuseau ne se relierait pas.

## Alternatives écartées

- Relier par montant et par jour : impossible entre deux devises, et ambigu quand deux achats se ressemblent.
- Payer la crypto directement depuis la poche : un mouvement de titres et son argent sont dans le même compte, et tout le
  modèle repose dessus.
