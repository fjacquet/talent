# Déployer Talent

Talent tourne à côté des autres applications : derrière le Traefik existant, avec sa propre base
dans le PostgreSQL existant. Tout se fait à la main, en `root`, sur le serveur.

## Prérequis

- Docker 25 ou plus récent, avec Compose v2.
- Traefik (fournisseur Docker), avec les points d'entrée `web` et `websecure` et le résolveur de
  certificats `letsencrypt`.
- Un conteneur PostgreSQL 15 ou plus récent, sur le même réseau Docker que Traefik.
- Un nom DNS qui pointe vers le serveur.
- Un accès en lecture à `ghcr.io` si l'image est privée : `docker login ghcr.io -u VOTRE_COMPTE`,
  avec un jeton `read:packages` comme mot de passe (saisi à l'invite, pas sur la ligne de commande).
- `openssl`.

## Première installation

### 1. Copier les fichiers

Depuis une copie du dépôt, sur votre poste (remplacez `srv.example.org`) :

```sh
ssh root@srv.example.org mkdir -p /opt/talent
cd deploy && scp -r README.md compose.yaml env.example sql root@srv.example.org:/opt/talent/
```

Toutes les commandes suivantes se lancent sur le serveur, dans `/opt/talent`.

### 2. Régler `.env`

C'est **le seul fichier à adapter**.

```sh
cd /opt/talent
cp -n env.example .env   # -n : ne remplace pas un .env déjà réglé
nano .env
```

Pour trouver les valeurs (remplacez `postgres` si le conteneur porte un autre nom) :

```sh
docker inspect postgres --format '{{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}'
docker exec postgres printenv POSTGRES_USER   # rien = postgres
```

`TALENT_IMAGE` se termine par le SHA complet (40 caractères) du commit de `main` à installer :
`git fetch && git rev-parse origin/main`, une fois la CI verte.

### 3. Sauvegarder toute l'instance PostgreSQL

Avant de toucher à une instance partagée. Vérifiez d'abord que l'espace libre dépasse largement la
taille des bases :

<!-- test: space -->
```sh
( set -a; . ./.env; set +a
  docker exec "$POSTGRES_CONTAINER" psql -U "$POSTGRES_SUPERUSER" -d postgres -c \
    'SELECT pg_size_pretty(sum(pg_database_size(datname))) AS bases FROM pg_database'
  df -h . )
```

Puis sauvegardez. Le fichier contient les données de toutes les applications : gardez-le protégé,
et copiez-le hors du serveur.

<!-- test: dump -->
```sh
( set -a; . ./.env; set +a
  umask 077
  dump="avant-talent-$(date +%F-%H%M%S).sql"
  docker exec "$POSTGRES_CONTAINER" pg_dumpall -U "$POSTGRES_SUPERUSER" > "$dump" &&
    tail -n 5 "$dump" | grep -q 'PostgreSQL database cluster dump complete' &&
    echo "Sauvegarde complète : $dump" ||
    { echo "ÉCHEC de la sauvegarde : $dump" >&2; false; } )
```

Si la commande annonce un échec, arrêtez-vous ici.

### 4. Créer les mots de passe

Une seule fois : la commande refuse de continuer si `secrets/` existe déjà.

<!-- test: secrets -->
```sh
( set -a; . ./.env; set +a
  : "${POSTGRES_CONTAINER:?}"
  umask 077
  [ ! -e secrets ] || { echo "secrets/ existe déjà : rien n'a été modifié" >&2; exit 1; }
  rm -rf secrets.tmp
  mkdir secrets.tmp || exit 1
  for role in owner app auth; do
    password=$(openssl rand -hex 32) &&
      printf 'postgres://talent_%s:%s@%s:5432/talent\n' "$role" "$password" "$POSTGRES_CONTAINER" \
        > "secrets.tmp/${role}_url" || exit 1
  done
  openssl rand -hex 32 > secrets.tmp/backup_password && mv secrets.tmp secrets )
```

Si elle échoue en cours de route, relancez-la : `secrets/` n'est créé qu'une fois complet.

### 5. Créer la base et les rôles

`sql/roles.sql` ne touche que la base `talent` et les rôles `talent_*`. Les mots de passe passent
par l'environnement et l'entrée standard, jamais par la ligne de commande (visible avec `ps`).

<!-- test: roles -->
```sh
( set -a; . ./.env; set +a
  password() { sed -n 's|.*//[^:]*:\([^@]*\)@.*|\1|p' "secrets/$1_url"; }
  export OWNER_PASSWORD="$(password owner)" APP_PASSWORD="$(password app)"
  export AUTH_PASSWORD="$(password auth)" BACKUP_PASSWORD="$(cat secrets/backup_password)"
  # Un mot de passe vide effacerait celui du rôle.
  [ -n "$OWNER_PASSWORD" ] && [ -n "$APP_PASSWORD" ] && [ -n "$AUTH_PASSWORD" ] && [ -n "$BACKUP_PASSWORD" ] ||
    { echo "Mot de passe vide : vérifiez secrets/. Rien n'a été modifié." >&2; exit 1; }
  { printf '\\getenv %s\n' 'owner_password OWNER_PASSWORD' 'app_password APP_PASSWORD' \
      'auth_password AUTH_PASSWORD' 'backup_password BACKUP_PASSWORD'
    cat sql/roles.sql
  } | docker exec -i -e OWNER_PASSWORD -e APP_PASSWORD -e AUTH_PASSWORD -e BACKUP_PASSWORD \
      "$POSTGRES_CONTAINER" psql -q -U "$POSTGRES_SUPERUSER" -d postgres )
```

Puis donnez les fichiers à l'utilisateur du conteneur (uid 65532), en lecture seule :

```sh
chown 65532:65532 secrets/*_url
chmod 400 secrets/*_url
```

### 6. Migrer et démarrer

<!-- test: start -->
```sh
docker compose run --rm migrate &&
  docker compose up -d --wait
```

## Vérifier l'état

```sh
docker compose ps                        # « healthy » attendu
docker compose logs --tail 50 app
curl -fsS https://talent.example.org/healthz   # votre TALENT_HOST ; réponse {"status":"ok"}
```

`healthy` signifie que l'application joint la base. Traefik ignore un conteneur qui n'est pas
`healthy` : si la base est arrêtée, le site répond **404** (page de Traefik), pas une erreur de
Talent. Regardez alors `docker compose ps` et l'état de PostgreSQL.

## Mettre à jour

1. Si `compose.yaml`, `sql/` ou `env.example` ont changé, recopiez les fichiers (première
   installation, étape 1) : `.env` et `secrets/` ne sont pas écrasés. Ajoutez à `.env` les nouveaux
   réglages de `env.example`.
2. Sauvegardez (première installation, étape 3). Si `sql/roles.sql` a changé, relancez ensuite la
   commande de l'étape 5 (sans le `chown`).
3. Notez la valeur actuelle de `TALENT_IMAGE` (`grep TALENT_IMAGE .env`), puis mettez la nouvelle.
4. Appliquez (la nouvelle image est téléchargée au passage ; si la migration échoue, l'application
   en place n'est pas touchée) :

<!-- test: update -->
```sh
docker compose run --rm migrate &&
  docker compose up -d --wait
```

## Revenir à l'image précédente

Remettez l'ancienne valeur de `TALENT_IMAGE` dans `.env`, puis :

<!-- test: rollback -->
```sh
docker compose up -d --wait
```

Seule l'image revient en arrière : les migrations déjà appliquées restent dans la base. Si
l'ancienne version ne fonctionne pas avec, il faut restaurer la seule base `talent` à partir de la
sauvegarde : c'est une opération manuelle, non décrite ici. Ne rejouez jamais tout le fichier sur
l'instance partagée.

## Où sont les secrets

Dans `/opt/talent/secrets/` (dossier lisible par `root` seul), jamais dans Git :

| Fichier | Contenu | Propriétaire, mode | Monté dans |
| --- | --- | --- | --- |
| `app_url` | adresse du rôle `talent_app` | 65532, 400 | `app` |
| `auth_url` | adresse du rôle `talent_auth` | 65532, 400 | `app` |
| `owner_url` | adresse du rôle `talent_owner` | 65532, 400 | `migrate` |
| `backup_password` | mot de passe de `talent_backup` | root, 600 | aucun |

Compose monte ces fichiers tels quels : avec un autre propriétaire ou mode, le conteneur ne peut
pas les lire (`permission denied`). `.env` ne contient aucun secret.

## Mémoire

`app` est limitée à 256 Mo (`mem_limit`), et Go vise à rester sous 200 Mo (`GOMEMLIMIT`). Au repos,
elle en utilise environ 10 Mo. Surveillez :

```sh
docker stats --no-stream
free -h
```
