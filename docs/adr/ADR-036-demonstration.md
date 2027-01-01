# ADR-036 : la démonstration vit à côté des vraies familles

## Statut

Acceptée le 1er janvier 2027, avec la version 0.29.

## Contexte

La démonstration n'existait que sur `http://localhost`. Pour montrer Talent à quelqu'un, il fallait le lancer sur sa propre
machine. Un second serveur avec sa propre base prendrait de la mémoire toute l'année pour quelques visites.

## Décision

`TALENT_DEMO=1` ajoute la famille fictive à n'importe quel serveur, à côté des vraies. Le réglage est éteint par défaut. Chacun y
entre sans clé, depuis l'écran de connexion.

- Le visiteur change tout ce qu'il veut dans les livres de cette famille. Elle est effacée et refaite au démarrage du serveur, puis
  chaque nuit à 3 h UTC. Seule la base connaît l'identifiant qu'elle efface ainsi : aucune autre famille ne peut l'être.
- Ce qui demande une clé d'accès lui est refusé (clés, codes, jetons, invitations, membres, nouvelle famille, suppression), sauf
  partager un compte et exporter, qui restent dans sa famille.
- Ce qui sort du serveur lui est refusé : logos, recherche de cotations, catégories par IA.
- Éteindre le réglage ferme aussi les visites en cours.

Sur `http://localhost`, rien de cela ne s'applique : la famille garde ce qu'on y essaie.

## Conséquences

- Bien : un lien suffit pour montrer Talent, sans mémoire en plus.
- Moins bien : des inconnus entrent dans la base des vraies familles. Ce qui les sépare est ce qui sépare déjà deux familles
  ([ADR-003](ADR-003-vie-privee-deux-fois.md)) : les contrôles de Go et ceux de PostgreSQL.
- Moins bien : les visiteurs d'une même journée voient ce que les autres ont écrit. L'écran le dit.

## Alternatives écartées

- Un second serveur avec son propre PostgreSQL : mieux séparé, mais de la mémoire prise pour presque rien.
- Une famille par visiteur : plus de code, et des lignes à effacer sans cesse.
- Une démonstration en lecture seule : on ne montre pas une saisie sans saisir.
