# ADR-035 : les noms connus s'apprennent des classements faits à la main

## Statut

Acceptée le 31 décembre 2026, avec la version 0.27. Remplace l'[ADR-012](ADR-012-noms-connus.md) sur ce qui alimente la liste.

## Contexte

La liste des noms connus ne changeait que par un ajout à la main ou un fichier. Un classement fait sur une opération n'y arrivait
donc jamais : chaque membre refaisait le même travail, et un nouvel import pouvait ramener l'ancienne catégorie.

## Décision

Quand une personne choisit une catégorie (saisie, détail, plusieurs opérations, aperçu d'un import), le nom du tiers, le sens et la
catégorie entrent dans la liste de la famille. C'est toujours le cas, **comptes privés compris**, sans réglage. Le montant, la date,
le compte et l'auteur n'y entrent jamais.

- Rien n'est appris de ce que Talent propose seul, d'un virement, d'une opération à plusieurs lignes ni d'un remboursement.
- Un nom déjà connu sous une autre catégorie ne change pas seul. L'écart est calculé à la lecture, sur les opérations que la personne
  voit, et elle le tranche : pour tous, ou une seule fois. Il se lit sur la dernière opération, qu'une personne, une règle ou un import
  l'ait classée. Seul « une seule fois » est enregistré.
- À l'import d'un CSV de camt-csv, le nom connu identique passe avant la colonne de catégorie, pour qu'une correction tienne.

## Conséquences

- Bien : un classement fait une fois sert à toute la famille, et à l'export vers camt-csv.
- Moins bien : le nom d'un commerce, d'un médecin ou d'une personne vu sur un compte privé peut être lu par la famille, avec le site trouvé pour lui. La page
  [Vie privée](../vie-privee.md) le dit. Ce qui ne doit pas s'y trouver se supprime de la liste.
- Moins bien : une erreur de classement est apprise aussi. Elle se corrige dans la liste, à plusieurs à la fois.

## Alternatives écartées

- Ne rien apprendre (ADR-012) : chacun refait le même classement.
- N'apprendre que des comptes partagés : la famille n'aurait pas les mêmes propositions, pour protéger un nom de magasin.
- Tout valider en lot avant d'apprendre : plus de cent noms à relire, et un oubli perd tout.
