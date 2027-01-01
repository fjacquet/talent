# ADR-005 : montants exacts, aucune conversion cachée

## Statut

Acceptée.

## Contexte

Une famille a des comptes en plusieurs devises. Un total faux et non signalé est l'échec à éviter.

## Décision

`NUMERIC` dans la base, des décimaux exacts en Go et dans le navigateur, des chaînes avec leur devise dans
l'API. Les soldes sont calculés, jamais enregistrés. Il y a un total par devise. Un change garde le montant
parti et le montant arrivé. Un taux absent reste absent : il ne vaut jamais 1.

## Conséquences

- Bien : 48 EUR restent 48 EUR ; un solde se recalcule toujours à partir des opérations.
- Moins bien : pas de total unique toutes devises confondues. Une exception, pour qui la
  choisit : [Ma situation dans une seule monnaie](ADR-034-une-seule-monnaie.md).
- Les soldes se recalculent à chaque lecture.

## Alternatives écartées

- Des nombres à virgule flottante : des centimes qui dérivent.
- Tout convertir dans une devise principale : des chiffres qu'aucune banque n'a écrits.
