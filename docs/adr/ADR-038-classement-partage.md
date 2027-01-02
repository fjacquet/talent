# ADR-038 : le classement par les noms est partagé

## Statut

Acceptée le 2 janvier 2027.

## Contexte

Talent et [camt-csv](https://github.com/fjacquet/camt-csv) disent la catégorie d'un tiers d'après les noms déjà classés et
d'après des mots, avec les mêmes règles écrites deux fois. Les deux copies avaient commencé à diverger.

## Décision

Le classement par les noms connus (même nom une fois nettoyé, puis famille de noms) et par les mots vient de la bibliothèque
[go-bankfiles](https://github.com/fjacquet/go-bankfiles) ([ADR-037](ADR-037-lecture-partagee.md)). Restent dans Talent les
noms exacts, les alias, l'apprentissage, l'enregistrement et l'ordre des étapes.

La clé d'un nom (`payee.Key`) est enregistrée dans notre base : la bibliothèque ne la change jamais.

## Conséquences

- Bien : une faute de classement se corrige une seule fois.
- Bien : « au », « aux » et « the » seuls ne font plus une famille de noms.
- Moins bien : changer une règle demande d'abord une version de la bibliothèque.

## Alternatives écartées

- Garder une copie dans chaque programme : elles divergent.
- Mettre tout l'ordre du classement dans la bibliothèque : les alias et l'apprentissage sont propres à Talent.
