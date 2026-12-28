# ADR-024 : le dossier impôts donne des chiffres sous les codes vaudois, et ne calcule pas l'impôt

## Statut

Acceptée.

## Contexte

Une fois par an, la famille reporte dans sa déclaration des soldes, des intérêts, des dividendes et des
dépenses que Talent connaît déjà. Chaque canton a son formulaire et son logiciel.

## Décision

Le dossier se calcule à chaque lecture par des requêtes sur les comptes que la personne lit : rien n'est
stocké ni figé. L'ordre, les noms et les codes sont ceux de la déclaration vaudoise (guide 2025), dans un
fichier du dépôt, `tax_codes.csv`. Ce qui manque vient en premier. Rien n'est converti ni plafonné : le
logiciel d'impôt le fait.

## Conséquences

- Bien : corriger une opération corrige le dossier.
- Bien : les chiffres servent dans tout canton ; seuls les codes sont vaudois.
- Bien : un chiffre inconnu est dit inconnu, jamais zéro.
- Moins bien : deux personnes qui ne lisent pas les mêmes comptes ont deux dossiers différents.
- Moins bien : une correction faite après l'envoi de la déclaration change aussi le dossier de cette année.

## Alternatives écartées

- Calculer l'impôt ou les plafonds.
- Figer une année.
- Un format par canton.
