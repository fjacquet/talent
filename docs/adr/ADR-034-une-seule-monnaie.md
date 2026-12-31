# ADR-034 : ma situation peut se lire dans une seule monnaie

## Statut

Acceptée le 31 décembre 2026, avec la version 0.23. Précise l'[ADR-005](ADR-005-montants-exacts.md).

## Contexte

Talent ne convertit rien : chaque total est donné par devise. Qui a des comptes en francs, en euros et en dollars ne voit donc
nulle part combien il a en tout.

## Décision

Chacun peut choisir, dans les réglages, de voir « Ma situation » sur l'accueil dans une seule monnaie. Par défaut, rien ne
change. C'est le seul endroit où des devises s'additionnent.

Chaque montant est converti au cours de son jour, ou du dernier jour publié dans les dix qui précèdent. Les cours sont ceux de la
Banque centrale européenne : un fichier public, téléchargé entier et gardé en mémoire. Rien de converti n'est enregistré, et
l'arrondi ne se fait qu'une fois, sur le total. Une monnaie sans cours est laissée de côté partout, et nommée avec son montant.

Le total est celui des comptes d'aujourd'hui, y compris ceux dont la personne ne voit que le solde. Ceux-là n'ont pas d'histoire
pour elle : la courbe ne les a pas, et l'écran le dit.

## Conséquences

- Bien : une réponse d'un coup d'œil, avec la date des cours.
- Bien : rien ne dit à la banque quelles monnaies la famille détient.
- Moins bien : la courbe bouge avec les monnaies, même sans aucune opération. L'écran et le réglage le disent.
- Moins bien : après un redémarrage, ou si la banque se tait plus de dix jours, l'accueil montre chaque monnaie à part et le dit.
- Moins bien : sans réseau, l'accueil montre chaque monnaie à part, avec la copie de l'appareil ; les cours n'y sont pas gardés.

## Alternatives écartées

- Convertir toute la courbe au cours d'aujourd'hui : le passé changerait chaque jour.
- Les cours de Yahoo Finance : le service verrait les monnaies suivies.
- Convertir aussi les rapports et les budgets : des chiffres qu'aucune banque n'a écrits.
