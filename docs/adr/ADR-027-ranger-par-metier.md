# ADR-027 : les écrans sont rangés par métier, d'après un seul plan

## Statut

Acceptée.

## Contexte

Les fonctions ajoutées une à une s'étaient posées un peu partout : les rapports mêlaient des choses sans
rapport, et plusieurs écrans ne s'atteignaient que depuis un autre. Sur un téléphone, on saisit, on vérifie et
on essaie un scénario ; le travail long se fait sur un ordinateur.

## Décision

Les écrans sont rangés en six espaces : au quotidien, banque, budget, placements, bilans et réglages. À faire
et Comptes servent à tous et ne sont dans aucun. Un seul plan, dans le code (`web/src/shell/areas.ts`), dit
pour chaque espace ses écrans, ses actions et les étapes de À faire qui le concernent. Le menu de l'ordinateur,
les pages d'espace et le menu complet du téléphone le lisent. Un test refuse un écran qui n'est ni dans un
espace ni nommé comme exception.

Le téléphone a un menu simple (accueil, vérifier, saisir, simuler) et un menu complet (accueil, espaces,
saisir, comptes). Le choix change le menu, jamais les écrans, et rien n'est interdit : un lien vers n'importe
quel écran marche dans les deux.

Chaque écran suit le même ordre : la réponse, puis ce que l'on peut faire maintenant, puis le détail. Ce qui
est rare est en haut à droite : des boutons sur un ordinateur, un menu ⋯ sur un téléphone.

## Conséquences

- Bien : une nouvelle fonction sait où aller, et le test le vérifie.
- Bien : une seule version de chaque écran, donc pas deux qui diffèrent.
- Moins bien : des habitudes changent, et certains écrans sont une touche plus loin.
- Moins bien : avec le menu simple, plusieurs écrans n'ont aucune entrée dans le menu du bas.

## Alternatives écartées

- L'ancien menu avec des titres de groupe : les rapports restaient un fourre-tout, et le téléphone ne changeait
  pas.
- Une liste de tâches : claire au début, vite longue, mal faite pour explorer.
