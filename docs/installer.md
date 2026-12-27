# Installer

## Essayer sur son ordinateur

Il suffit de Docker :

```sh
git clone https://github.com/fjacquet/talent.git && cd talent
docker compose up --build --wait
```

Talent répond sur `http://localhost:8080`. Choisissez « Entrer comme Alix » ou « Entrer comme
Sacha » : c'est une famille fictive, déjà remplie. Pour essayer avec votre propre famille, demandez
un lien d'inscription ; la démonstration reste disponible à côté :

```sh
docker compose exec talent /talent invite-space
```

C'est un bac à sable : ses mots de passe sont publics et
rien n'y est sauvegardé. `docker compose down --volumes` efface tout.

## Installer sur un serveur

L'image publiée existe pour les processeurs `amd64` et `arm64`. Il faut Docker, Traefik et PostgreSQL. Le guide couvre l'installation, les invitations, les mises à
jour, les sauvegardes et la restauration :
[deploy/README.md](https://github.com/fjacquet/talent/blob/main/deploy/README.md).

**Pas de vrais comptes avant une première sauvegarde vérifiée.**

## Développer

Les commandes sont dans le [README](https://github.com/fjacquet/talent#développer).
