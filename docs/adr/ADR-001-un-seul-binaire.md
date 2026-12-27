# ADR-001 : un seul binaire Go, interface web comprise

## Statut

Acceptée.

## Contexte

Talent s'installe sur un serveur modeste, à côté d'autres applications, et une personne seule l'exploite.

## Décision

Un binaire Go sert l'API JSON et l'interface web, embarquée à la compilation. Les migrations de la base
y sont aussi. Il démarre et reste en marche quand la base est arrêtée ; seul `/healthz` le signale.

## Conséquences

- Bien : une seule image à déployer et à revenir en arrière ; API et interface ont toujours la même version.
- Moins bien : la moindre retouche de l'interface demande de reconstruire et redéployer le binaire.

## Alternatives écartées

- Des services séparés : trop à exploiter pour la charge attendue.
- Un serveur web à part pour les fichiers : une pièce de plus, sans gain.
