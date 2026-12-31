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

Le 30 décembre 2026 aussi : pour un titre détenu qui a un ISIN et pas de cotation, le serveur la choisit,
pour que son cours se mette à jour. L'ISIN part alors sans qu'on appuie sur un bouton, avec la date d'un
prix connu, à l'ouverture des positions par une personne qui peut modifier le compte. Il retient, dans
l'ordre : une cotation dans la monnaie du titre dont le cours de ce jour-là est à 5 % au plus de ce prix ;
sinon la première que donne la recherche par ISIN, quelle que soit sa monnaie. Une mauvaise cotation
fausse le patrimoine : un symbole deviné n'est retenu que si le cours concorde. Rien si la nature diffère
ou si une division est en doute, et un choix fait par une personne n'est jamais changé.

La recherche par ISIN ne donne qu'une cotation, souvent à Londres, alors qu'un même fonds peut être coté à
Zurich en francs sous la même racine. Pour un titre en francs sans réponse en francs, le serveur essaie
donc la racine suivie de `.SW`. La racine seule ne prouve rien (deux fonds différents peuvent la
partager) : d'où le contrôle du cours. Le dialogue « Choisir la cotation » la propose aussi.

La première version de cette règle, le même jour, ne choisissait jamais une autre monnaie. Elle est
remplacée : le cours et la monnaie vrais sont montrés et comptés tels quels, sans aucune conversion.

Yahoo Finance n'est pas un annuaire d'ISIN : sa recherche en ignore certains, même de titres qu'il cote.
Quand elle ne donne rien pour un ISIN, le serveur le cherche chez OpenFIGI, annuaire public, gratuit et
sans clé, qui donne ses symboles par bourse. Il garde ceux de sept bourses dont Yahoo connaît le suffixe,
la Suisse d'abord, et demande leur cours à Yahoo. Ces symboles viennent de l'ISIN : ils valent ceux de la
recherche. Un refus d'OpenFIGI n'arrête pas les cours.

Le 31 décembre 2026 : un titre sans ISIN, comme ceux de Revolut, est cherché de même par son symbole, qui part donc
aussi sans qu'on appuie. Un symbole n'est qu'une supposition : seules comptent les cotations de ce symbole exact, dans
la monnaie du titre et à 5 % au plus du prix connu. La crypto reste au choix d'une personne : ses paires sont souvent
dans une autre monnaie, et le contrôle du cours ne peut pas se faire.

## Conséquences

- Bien : ni quantité, ni montant, ni compte, ni nom ne sort, et c'est le serveur qui demande, jamais
  l'appareil (ADR-007).
- Bien : la source et la date du cours sont affichées. Un cours saisi ou importé garde le dessus.
- Yahoo voit l'adresse du serveur et les symboles suivis. Les trois indices partent même d'un serveur sans
  aucun titre.
- OpenFIGI voit l'adresse du serveur et les seuls ISIN que Yahoo ignore, rien d'autre.
- Moins bien : le service n'est pas officiel et peut changer ou refuser. Une panne laisse le dernier cours
  connu, avec sa date ; un titre sans cours a une valeur inconnue, jamais zéro.

## Alternatives écartées

- Saisie et fichiers seulement : gardés, mais trop de travail pour être le seul moyen.
- Demander chaque ISIN à OpenFIGI : plus de titres révélés à un second service, sans besoin.
- Demander les cours depuis le navigateur : la politique CSP l'interdit, et Yahoo verrait chaque personne.
