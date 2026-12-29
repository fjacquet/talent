# ADR-029 : un projet appartient à la famille et sort ses opérations des budgets

## Statut

Acceptée le 29 décembre 2026, avec la version 0.12.

## Contexte

Une grosse dépense passagère, travaux ou voyage, fait déborder le budget du mois et fausse les moyennes dont Talent tire
la prévision et les montants proposés. La marque « hors des rapports et des budgets » la cachait aussi des rapports, et ne
disait pas ce que l'ensemble coûte.

## Décision

Un projet est un objet de la famille, comme une catégorie : un nom, un montant prévu, une devise. Une opération est dans un
projet ou aucun. Elle sort des budgets, des habitudes et de la moyenne du mois ; elle reste dans les soldes, les rapports
et le dossier impôts. Les sommes d'un projet sont calculées à la lecture, sur les opérations que la personne lit.

## Conséquences

- Bien : deux membres qui lisent les mêmes comptes voient le même budget. Un projet privé aurait changé le budget de son
  seul auteur, ou révélé son existence aux autres.
- Bien : supprimer un projet ne touche pas à ses opérations.
- Moins bien : son nom et son montant prévu sont lus par toute la famille. L'écran le dit à la création.
- Moins bien : le total d'un projet peut différer d'une personne à l'autre. La page le dit toujours, pour ne pas laisser
  deviner qu'une opération manque.

## Alternatives écartées

- Un projet par ligne de répartition : plus fin, mais un choix de plus à chaque achat.
- Un budget ordinaire avec ses propres catégories : le mois resterait gonflé, et les rapports par catégorie coupés en deux.
