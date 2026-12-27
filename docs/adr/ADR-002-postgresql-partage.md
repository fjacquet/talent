# ADR-002 : PostgreSQL partagé, avec des rôles séparés

## Statut

Acceptée.

## Contexte

Le serveur a déjà une instance PostgreSQL, partagée avec d'autres applications.

## Décision

Talent y prend une base `talent` et cinq rôles `talent_*` : un qui migre, un qui sert les demandes, un
pour la connexion (seul à lire les sessions, les clés et les invitations), un propriétaire des fonctions
de contrôle des droits, un pour la sauvegarde. Rien ne sort de cette base ni de ces rôles.

## Conséquences

- Bien : pas de seconde instance à nourrir en mémoire ni à mettre à jour ; chaque rôle a peu de pouvoir.
- Moins bien : un superutilisateur de l'instance voit tout ; une panne ou une mise à jour de l'instance
  touche Talent ; aucun droit global (`pg_read_all_data`) n'est utilisable.
- La restauration ne doit toucher que la base `talent`.

## Alternatives écartées

- Une instance dédiée : plus isolée, mais un service de plus sur un petit serveur.
- Un seul rôle : une faille de l'application donnerait tous les pouvoirs.
