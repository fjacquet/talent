# ADR-030 : un alias groupe des tiers par le début de leur nom, sans rien écrire sur eux

## Statut

Acceptée le 30 décembre 2026.

## Contexte

Une enseigne a un tiers par magasin. Un rapport en montrait dix lignes et jamais le total. Fusionner les tiers donne le
total mais perd le magasin, et chaque nouvelle succursale demande un geste de plus. Raccourcir le nom à l'import, comme
Talent le faisait pour « COOP-2231 MONTREUX », perd aussi le détail.

## Décision

Un alias est un objet de la famille : un nom, un ou plusieurs débuts, une catégorie proposée. Il prend les tiers dont le
nom commence par un de ces débuts, en mots entiers ; le début le plus long de tous les alias l'emporte. L'appartenance est
calculée à la lecture, sur les tiers que la personne voit, et n'est écrite nulle part.

Le nom d'un tiers garde donc désormais le numéro court et le lieu du magasin. Un numéro en fin de texte, ou long, part
encore : c'est souvent la référence du paiement, et chaque paiement ferait un tiers.

Talent propose un alias quand il prendrait au moins trois tiers en vue. Il n'en crée aucun seul. Un refus reste à la personne qui refuse.

L'appareil peut ne pas montrer les groupes. Ce choix ne touche ni aux alias ni à la catégorie proposée : le serveur la propose
à toute la famille, et deux appareils ne doivent pas classer autrement le même import.

## Conséquences

- Bien : une succursale jamais vue entre dans l'alias, avec sa catégorie, sans rien ajouter.
- Bien : supprimer un alias ne touche ni aux tiers ni aux opérations.
- Moins bien : deux membres peuvent voir deux totaux pour un même alias, puisqu'ils ne voient pas les mêmes tiers. Le nom
  et les débuts d'un alias, eux, sont lus par toute la famille ; l'écran le dit.
- Moins bien : un début trop court prend trop. L'écran montre les tiers pris avant d'enregistrer.
- Moins bien : les tiers déjà raccourcis restent un seul tiers. La liste des tiers s'allonge.
- Moins bien : la liste filtrée par un alias ne s'ouvre pas hors ligne.

## Alternatives écartées

- Rattacher chaque tiers à la main : sûr, mais la liste est à refaire à chaque succursale.
- Fusionner : existe et reste utile pour un vrai doublon, mais perd le magasin.
- Grouper sans rien enregistrer : aucun geste, mais ni nom choisi ni correction possible.
- Des refus communs à la famille : un début refusé aurait pu trahir un tiers privé.
