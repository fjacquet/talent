# ADR-019 : les cours viennent de Yahoo Finance

## Statut

Acceptée.

## Contexte

La valeur d'un titre ou d'une crypto demande un cours par jour. Le saisir à la main ne tient pas dans la
durée. Les services officiels demandent une clé, un compte ou un abonnement.

## Décision

Le serveur demande les cours à Yahoo Finance, sans clé. C'est allumé par défaut et `TALENT_QUOTES=off`
l'éteint. Seuls partent le texte cherché (symbole ou ISIN), les symboles confirmés et une date.

Le 30 décembre 2026 : l'accueil montre aussi le SMI, le S&P 500 et le Bitcoin, à chaque famille, avec ou
sans titres. Le serveur demande ces trois symboles fixes, listés dans un fichier livré avec Talent, au plus
une fois par jour et par indice pour toutes les familles, et une fois de plus après un redémarrage. Les
clôtures restent en mémoire, sans table. `TALENT_QUOTES=off` arrête aussi ces demandes.

Le 30 décembre 2026 aussi : pour un titre détenu qui a un ISIN et pas de cotation, le serveur la choisit
quand il n'y a pas de doute, pour que son cours se mette à jour. L'ISIN part alors sans qu'on appuie sur
un bouton, avec la date d'un prix connu, à l'ouverture des positions par une personne qui peut modifier le
compte. La cotation retenue est dans la monnaie du titre et son cours de ce jour-là est à 5 % au plus de
ce prix, sans division depuis. Dans le doute, rien : une mauvaise cotation fausse le patrimoine, et une
autre monnaie déplacerait la valeur vers un autre total. Jamais sur le seul symbole.

## Conséquences

- Bien : ni quantité, ni montant, ni compte, ni nom ne sort, et c'est le serveur qui demande, jamais
  l'appareil (ADR-007).
- Bien : la source et la date du cours sont affichées. Un cours saisi ou importé garde le dessus.
- Yahoo voit l'adresse du serveur et les symboles suivis. Les trois indices partent même d'un serveur sans
  aucun titre.
- Moins bien : le service n'est pas officiel et peut changer ou refuser. Une panne laisse le dernier cours
  connu, avec sa date ; un titre sans cours a une valeur inconnue, jamais zéro.

## Alternatives écartées

- Saisie et fichiers seulement : gardés, mais trop de travail pour être le seul moyen.
- Demander les cours depuis le navigateur : la politique CSP l'interdit, et Yahoo verrait chaque personne.
