# ADR-037 : la lecture des fichiers bancaires est partagée

## Statut

Acceptée le 2 janvier 2027. Remplace l'[ADR-011](ADR-011-lecture-des-fichiers.md).

## Contexte

Talent et [camt-csv](https://github.com/fjacquet/camt-csv) lisent les mêmes fichiers et classent les mêmes tiers, chacun avec son
propre lecteur. Les deux ont divergé : une faute corrigée d'un côté restait de l'autre.

## Décision

Une bibliothèque publique, [go-bankfiles](https://github.com/fjacquet/go-bankfiles), contient les lecteurs et le nettoyage des noms.
Des octets en entrée, des valeurs en sortie ; elle ne devine jamais une valeur. Une faute y est corrigée avec un test, quel que soit
le programme qui l'a montrée. Ce que seul Talent veut reste dans Talent.

## Conséquences

- Bien : une faute se corrige une seule fois.
- Bien : les clés des lignes, enregistrées dans la base de Talent, sont tenues par un test de la bibliothèque.
- Moins bien : un changement de lecture demande d'abord une version de la bibliothèque.

## Alternatives écartées

- Garder deux lecteurs : ils divergent.
- Faire dépendre camt-csv de Talent, comme jusqu'ici : un programme qui dépend de tout le module d'un autre.
