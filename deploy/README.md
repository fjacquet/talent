# Déployer Talent

Talent tourne à côté des autres applications : derrière le Traefik existant, avec sa propre base
dans le PostgreSQL existant. Tout se fait à la main, en `root`, sur le serveur.

## Prérequis

- Docker Engine 25 ou plus récent et Docker Compose 2.24.1 ou plus récent (`docker compose version`).
- Traefik (fournisseur Docker), avec les points d'entrée `web` et `websecure` et un résolveur de
  certificats. Si le proxy tient un journal d'accès : le texte cherché et les noms de tiers passent
  dans l'adresse (paramètres de requête), le journal ne doit donc pas les garder.
- Un conteneur PostgreSQL 18 ou plus récent, sur le même réseau Docker que Traefik.
- Talent joignable **seulement à travers le proxy** : la limite d'essais se fie à l'adresse que le
  proxy ajoute, un port publié la contourne.
- Un nom DNS qui pointe vers le serveur.
- Un accès en lecture à `ghcr.io` si l'image est privée : `docker login ghcr.io -u VOTRE_COMPTE`,
  avec un jeton `read:packages` comme mot de passe (saisi à l'invite, pas sur la ligne de commande).
- `openssl`, `curl`, `bzip2`.
- Un espace de stockage **hors du serveur**, chez un autre fournisseur, pour les sauvegardes.

## Première installation

### 1. Copier les fichiers

Depuis une copie du dépôt, sur votre poste (remplacez `srv.example.org`) :

```sh
ssh root@srv.example.org mkdir -p /opt/talent
cd deploy && scp -r README.md compose.yaml env.example sql backup.sh restore-check.sh \
  backup.env.example systemd root@srv.example.org:/opt/talent/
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
docker exec postgres printenv POSTGRES_USER   # rien = postgres, sauf si POSTGRES_USER_FILE est défini
docker exec postgres sh -c 'cat "$POSTGRES_USER_FILE"'   # dans ce cas, le nom est dans ce fichier
```

`TRAEFIK_CERTRESOLVER` est le nom déjà utilisé par les autres sites. Il se lit sur les labels d'un
conteneur que Traefik sert en HTTPS :

```sh
docker inspect NOM_DU_CONTENEUR --format '{{json .Config.Labels}}' | tr ',' '\n' | grep certresolver
```

`TALENT_IMAGE` se termine par le SHA complet (40 caractères) du commit de `main` à installer :
`git fetch && git rev-parse origin/main` (sur votre poste, dans la copie du dépôt), une fois la CI verte.

### 3. Sauvegarder toute l'instance PostgreSQL

Avant de toucher à une instance partagée. Vérifiez d'abord que l'espace libre, ici et sur le disque
des données de PostgreSQL, dépasse largement la taille des bases :

<!-- test: space -->
```sh
( set -a; . ./.env; set +a
  docker exec "$POSTGRES_CONTAINER" psql -U "$POSTGRES_SUPERUSER" -d postgres -c \
    'SELECT pg_size_pretty(sum(pg_database_size(datname))) AS bases FROM pg_database'
  df -h .
  docker exec "$POSTGRES_CONTAINER" df -h /var/lib/postgresql )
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
docker compose run --rm talent-migrate &&
  docker compose up -d --wait
```

Installez ensuite les [sauvegardes](#sauvegardes). **Aucune vraie saisie** avant que la minuterie
soit installée, que `./backup.sh` ait réussi et que `./restore-check.sh` soit passé. Gardez hors du
serveur le mot de passe restic, les identifiants du stockage et `.env`
([Sauvegardes, point 2](#2-créer-le-mot-de-passe-et-les-réglages)).

## Inviter

`TALENT_OPERATOR` (le nom affiché de l'hébergeur) doit être rempli dans `.env` : il est annoncé à
chaque personne avant son inscription. Sans lui, aucune invitation n'est créée. Après une modification : `docker compose up -d --wait`.

`invite-space` crée une famille **séparée**, avec une seule personne. Deux familles ne pourront pas
être réunies plus tard : pour des personnes qui doivent partager des comptes, n'invitez que la
première avec cette commande. Elle invite ensuite les autres depuis **Réglages**, sur la page de la
famille.

Un navigateur ou une application installée qui a déjà ouvert le site garde l'ancienne version tant
que vous n'avez pas touché « Mettre à jour » : ouvrez d'abord le site, touchez ce bouton, puis
ouvrez le lien d'invitation. Si vous avez utilisé l'ancienne page d'essai sur iPhone, supprimez la
clé d'accès `essai` de cette adresse dans l'application de mots de passe du téléphone, et
l'ancienne icône.

Pour inviter une famille :

<!-- test: invite -->
```sh
docker compose exec -T talent /talent invite-space
```

La commande affiche un lien valable 48 heures, à usage unique : transmettez-le vous-même à la
personne.

Pour quelqu'un qui n'a plus ni clé d'accès ni code de secours, **après avoir vérifié son identité
par un autre canal** : trouvez son identifiant, puis créez le lien. Qui détient ce lien devient cette
personne. L'ouvrir révoque ses anciennes clés, ses sessions et ses codes.

```sh
( set -a; . ./.env; set +a
  docker exec "$POSTGRES_CONTAINER" psql -U "$POSTGRES_SUPERUSER" -d talent \
    -c 'SELECT id, name FROM talent.app_user ORDER BY name' )
docker compose exec -T talent /talent invite-recovery IDENTIFIANT
```

## Cours automatiques

Pour les marchés de l'accueil, le serveur demande à **Yahoo Finance** le SMI, le S&P 500 et le Bitcoin, pour
toutes les familles, avec ou sans titres : au plus une fois par jour et par indice, et une fois de plus après
un redémarrage.

Pour les titres et la crypto détenus dont la cotation est choisie, par une personne ou par Talent (l'ISIN d'un titre,
sinon son symbole, part alors de lui-même), le
serveur demande les cours à **Yahoo Finance** (`query1.finance.yahoo.com`, en HTTPS), à l'ouverture de
Talent et au plus une fois par jour et par position. Seuls partent un symbole, un ISIN lors d'une
recherche, et une date : ni quantité, ni montant, ni nom. Yahoo voit l'adresse du serveur. Le service
n'est pas officiel : il peut refuser ou changer ; un refus arrête les demandes jusqu'au lendemain.

Un ISIN que Yahoo Finance ne connaît pas est cherché dans l'annuaire public **OpenFIGI**
(`api.openfigi.com`, en HTTPS, sans clé), qui ne reçoit que cet ISIN et voit l'adresse du serveur.

Pour qui choisit de voir sa situation dans une seule monnaie, le serveur télécharge le fichier public des cours de la
**Banque centrale européenne** (`www.ecb.europa.eu`, en HTTPS), le même pour tous, quatre fois par jour au plus, ou
chaque heure tant qu'il n'obtient pas de réponse. Il le garde en mémoire.

Pour tout éteindre, mettez `TALENT_QUOTES=off` dans `.env`, puis `docker compose up -d --wait`. Les cours
déjà reçus restent, la saisie et les fichiers CSV aussi.

## Assistant IA (MCP)

Éteint par défaut. `TALENT_MCP=on` dans `.env`, puis `docker compose up -d --wait`, ouvre l'adresse
`/mcp` : chaque personne peut alors créer dans ses réglages un jeton qui laisse un assistant **lire** ce
qu'elle voit. Les réponses, montants compris, partent chez le service d'IA de cette personne. Il faut la
migration 26 (`docker compose run --rm talent-migrate`). Remis à `off`, `/mcp` répond comme une adresse
inconnue et les jetons ne servent plus, sans être effacés. Voir
[le guide](https://fjacquet.github.io/talent/assistant/).

## Démonstration

Éteinte par défaut. `TALENT_DEMO=1` dans `.env`, puis `docker compose up -d --wait`, ajoute une famille
fictive à côté des vraies : **n'importe qui** y entre sans clé, depuis l'écran de connexion. Il faut la
migration 39 (`docker compose run --rm talent-migrate`).

Les visiteurs y écrivent ce qu'ils veulent et se voient entre eux. La famille est effacée et refaite au
démarrage, puis chaque nuit à 3 h UTC. Pour repartir de zéro juste avant de montrer Talent :

```sh
docker compose restart talent
```

Un visiteur ne peut ni inviter, ni ajouter une clé, ni créer une famille, ni faire sortir une demande du
serveur (logos, cotations, IA). Remis à `0`, plus personne n'entre et les visites en cours s'arrêtent ; la
famille fictive reste dans la base, inaccessible. Voir
[la décision](https://fjacquet.github.io/talent/adr/ADR-036-demonstration/).

## Familles supprimées

Un administrateur supprime sa famille depuis l'application : elle devient aussitôt inaccessible.
Pendant 30 jours, vous pouvez la rétablir avec l'identifiant affiché à ses administrateurs :

```sh
docker compose exec -T talent /talent restore-space              # les familles supprimées : identifiant, nom, échéance
docker compose exec -T talent /talent restore-space IDENTIFIANT
```

Ensuite, le serveur l'efface lui-même, au démarrage puis une fois par jour. Pour le faire à la main :

```sh
docker compose exec -T talent /talent purge
```

Les sauvegardes perdent une famille au plus tard 12 mois après son effacement (voir [Sauvegardes](#sauvegardes)). Après
la restauration d'une sauvegarde, les familles supprimées à sa date le sont toujours, et celles dont
les 30 jours sont passés sont effacées au démarrage. Une famille supprimée **après** l'instantané
redevient accessible : ses administrateurs doivent la supprimer à nouveau.

## Changer les catégories de départ

Une nouvelle famille reçoit les catégories de
[`categories.yaml`](../internal/ledger/names/categories.yaml), en français, anglais, allemand ou italien selon la
langue choisie à l'inscription. Dans ce fichier, `name` est le nom français ; `en`, `de` et `it` donnent les
autres et, absents, reprennent celui d'une catégorie de départ du même `name`, sinon `name`. Pour votre propre liste, posez un fichier du même format (celui de
`camt-csv` convient tel quel) à côté de `compose.yaml`, lisible par tous (`chmod 644`), et ajoutez
au service `talent` :

```yaml
    volumes: ["./categories.yaml:/categories.yaml:ro"]
    environment:
      TALENT_CATEGORIES_FILE: /categories.yaml   # à ajouter aux réglages déjà présents
```

Un fichier faux empêche le démarrage, et le journal dit pourquoi. Le fichier ne sert qu'à la création
d'une famille : ensuite, chacune modifie ses catégories dans les réglages de l'application.

La liste des marques et de leurs sites, qui sert à chercher les logos, se remplace de la même façon :
un fichier de lignes `nom;site` (voir [`merchants.csv`](../internal/ledger/names/merchants.csv)) et
`TALENT_MERCHANTS_FILE`.

## Catégories proposées par une IA (facultatif)

Sans ces réglages, rien n'est proposé et rien ne part. Pour les activer, choisissez un service de la forme
« OpenAI compatible » (`/chat/completions`), posez sa clé dans `secrets/ai_key` (`chown 65532:65532` et `chmod 400`,
comme les autres) et ajoutez au service `talent` de `compose.yaml` :

```yaml
    environment:      # à ajouter aux réglages déjà présents
      TALENT_AI_URL: https://ai.example.org/v1
      TALENT_AI_MODEL: nom-du-modele
      TALENT_AI_KEY_FILE: /run/secrets/ai_key
    secrets: [app_url, auth_url, ai_key]
```

et sous la clé `secrets:` du fichier, `ai_key: {file: ./secrets/ai_key}`. Ce qui part vers ce service est
décrit dans [Vie privée](../docs/vie-privee.md#ce-qui-sort-du-serveur) : prévenez les familles, et lisez ses
conditions de conservation. Les noms des catégories de départ sont envoyés au service : si vous avez posé votre propre liste avec
`TALENT_CATEGORIES_FILE`, ce sont les vôtres, n'y mettez donc aucun nom de personne. Chaque famille a au plus 20 demandes par
jour, comptées en mémoire : un redémarrage les remet à zéro, et il n'y a pas de limite pour tout le
serveur. `TALENT_AI_URL` est en `https` ; `http` n'est accepté que pour `localhost`, une adresse privée
ou un nom sans point (un autre service du réseau Docker).

## Vérifier l'état

```sh
docker compose ps                        # « healthy » attendu
docker compose logs --tail 50 talent
curl -fsS https://talent.example.org/healthz   # votre TALENT_HOST ; réponse {"status":"ok"}
```

`healthy` signifie que l'application joint la base. Traefik ignore un conteneur qui n'est pas
`healthy` : si la base est arrêtée, le site répond **404** (page de Traefik), pas une erreur de
Talent. Regardez alors `docker compose ps` et l'état de PostgreSQL.

## Mettre à jour

1. Si les fichiers de `deploy/` ont changé, recopiez les fichiers (première
   installation, étape 1) : `.env` et `secrets/` ne sont pas écrasés. Ajoutez à `.env` les nouveaux
   réglages de `env.example`. Si `systemd/` a changé, recopiez les unités (Sauvegardes, point 5).
2. Sauvegardez (première installation, étape 3), puis lancez `./backup.sh` : c'est cet instantané
   qui sert en cas de retour arrière. Notez son identifiant (ligne `snapshot … saved`). Un
   avertissement « n'est pas notée dans la base » est attendu si la version en place ne connaît pas
   encore la ligne « Dernière sauvegarde ». Si
   `sql/roles.sql` a changé, relancez ensuite la commande de l'étape 5 (sans le `chown`).
3. Notez la valeur actuelle de `TALENT_IMAGE` (`grep TALENT_IMAGE .env`), puis mettez la nouvelle.
4. Appliquez (la nouvelle image est téléchargée au passage ; si la migration échoue, l'application
   en place n'est pas touchée) :

<!-- test: update -->
```sh
docker compose run --rm talent-migrate &&
  docker compose up -d --wait
```

## Revenir à l'image précédente

Remettez l'ancienne valeur de `TALENT_IMAGE` dans `.env`, puis :

<!-- test: rollback -->
```sh
docker compose up -d --wait
```

Seule l'image revient en arrière : les migrations déjà appliquées restent dans la base. Si
l'ancienne version ne fonctionne pas avec, [restaurez la base `talent`](#restaurer-la-base-talent)
à partir de l'instantané pris avant la mise à jour. Ne rejouez jamais tout le fichier
`pg_dumpall` sur l'instance partagée.

Une image d'avant les cours automatiques lit un cours sans sa devise et peut donc fausser des totaux :
avant d'y revenir, videz-les avec
`docker exec "$POSTGRES_CONTAINER" psql -U "$POSTGRES_SUPERUSER" -d talent -c 'DELETE FROM talent.quote'`.
Ils reviennent d'eux-mêmes après la mise à jour suivante.

## Sauvegardes

Toutes les heures, `backup.sh` envoie la seule base `talent`, chiffrée par restic, hors du serveur. Il
garde tous les instantanés des 7 derniers jours, puis un par jour sur 14 jours, un par semaine sur
8 semaines et un par mois sur 12 mois. Les autres bases de l'instance n'y sont pas.

### 1. Installer restic

La version des dépôts Debian ou Ubuntu peut être trop ancienne (il faut 0.17 ou plus). Prenez le
binaire officiel (serveur `x86_64`), vérifié par son empreinte :

```sh
( cd "$(mktemp -d)" &&
  curl -fsSLO https://github.com/restic/restic/releases/download/v0.20.0/restic_0.20.0_linux_amd64.bz2 &&
  echo '0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7  restic_0.20.0_linux_amd64.bz2' | sha256sum -c - &&
  bunzip2 restic_0.20.0_linux_amd64.bz2 &&
  install -m 755 restic_0.20.0_linux_amd64 /usr/local/bin/restic &&
  restic version )
```

### 2. Créer le mot de passe et les réglages

<!-- test: restic-password -->
```sh
( umask 077
  [ ! -e secrets/restic_password ] || { echo "secrets/restic_password existe déjà : rien n'a été modifié" >&2; exit 1; }
  openssl rand -hex 32 > secrets/restic_password )
```

<!-- test: backup-env -->
```sh
cp -n backup.env.example backup.env   # -n : ne remplace pas un réglage existant
chmod 600 backup.env
```

Réglez `backup.env` (`nano backup.env`) : `RESTIC_REPOSITORY`, les identifiants du stockage,
`PG_CONTAINER`, et si possible `BACKUP_PING_URL` et `RESTORE_PING_URL` (voir Alerte et Vérification mensuelle).

**Maintenant, copiez hors du serveur**, dans un gestionnaire de mots de passe : le contenu de
`secrets/restic_password`, l'adresse du dépôt, les identifiants du stockage et le fichier `.env`.
**Sans le mot de passe et les identifiants, rien n'est récupérable** si le serveur est perdu.

### 3. Créer le dépôt

Une seule fois :

<!-- test: repo-init -->
```sh
( set -a; . ./backup.env; set +a
  restic init )
```

### 4. Première sauvegarde

<!-- test: first-backup -->
```sh
./backup.sh
```

« Sauvegarde et conservation réussies. » est attendu. Sinon le message dit ce qui a échoué : la
**sauvegarde** (rien n'a été ajouté) ou la **conservation** (la sauvegarde est faite, mais les
anciens instantanés n'ont pas été supprimés). `pg_dump` se connecte dans le conteneur PostgreSQL
sans mot de passe, ce que permet l'image officielle.

Vérifiez tout de suite que cet instantané se restaure, sans attendre la
[vérification mensuelle](#vérification-mensuelle) : `./restore-check.sh`.

### 5. Activer les minuteries

Une pour la sauvegarde, toutes les heures, une pour la
[vérification mensuelle](#vérification-mensuelle).

```sh
cp systemd/talent-*.service systemd/talent-*.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now talent-backup.timer talent-restore-check.timer
systemctl start talent-backup.service          # un essai dans les conditions de la minuterie
journalctl -u talent-backup -n 30 --no-pager
systemctl list-timers 'talent-*'               # sauvegarde dans l'heure, vérification le 1er du mois
```

### Alerte

Une sauvegarde de plus de 3 heures doit alerter. Créez chez un service de surveillance externe
un contrôle qui attend un signal au moins toutes les 3 heures, et mettez son adresse dans
`BACKUP_PING_URL` : `backup.sh` l'appelle dès que la sauvegarde a réussi, même si la
conservation échoue ensuite. Cet échec-là se voit dans le journal et dans
`systemctl status talent-backup.service`.

L'application le dit aussi : `backup.sh` note dans la base l'heure de la dernière sauvegarde
envoyée, et les Réglages des administrateurs d'une famille affichent « Dernière sauvegarde : il y a 40 min ». Au-delà de 3 heures,
un avertissement s'y affiche, et sur leur accueil. Rien n'apparaît tant qu'aucune sauvegarde n'a été
notée. Cela ne remplace pas la surveillance externe : la ligne ne se voit qu'en ouvrant
l'application, et pas quand le serveur est arrêté. Le délai de 3 heures est fixe et suppose la
minuterie horaire : avec une sauvegarde par jour, l'avertissement reste affiché la plupart du temps. Une base restaurée donne l'heure de la
sauvegarde précédant la copie (à la comparaison des lignes, `talent.last_backup` peut donc en
avoir une de moins après la toute première sauvegarde).

Âge du dernier instantané, à la main :

<!-- test: age -->
```sh
( set -a; . ./backup.env; set +a
  restic snapshots --tag talent latest )
```

Un message sur un dépôt verrouillé (`repository is already locked`) après une coupure : vérifiez
qu'aucune sauvegarde ne tourne, puis lancez `restic unlock` avec les mêmes réglages.

### Vérification mensuelle

Le 1er de chaque mois, dans la nuit, `talent-restore-check.timer` restaure le dernier instantané dans un
PostgreSQL jetable (sans réseau, 512 Mo et un processeur au plus, supprimé ensuite) : il faut cette
mémoire de libre, et l'instantané est téléchargé. L'instance réelle n'est pas modifiée. Pour être
averti d'un échec, créez chez le même service de surveillance un second contrôle qui attend un signal au
moins tous les 32 jours, et mettez son adresse dans `RESTORE_PING_URL` (`backup.env`) : le script l'appelle
quand la vérification a réussi. Sans elle, un échec ne se voit que dans le journal et l'état du service :

```sh
systemctl status talent-restore-check.service   # « failed » si la dernière vérification a échoué
journalctl -u talent-restore-check -n 40 --no-pager
```

Pour la lancer maintenant :

<!-- test: restore-check -->
```sh
./restore-check.sh
```

Le script vérifie l'espace disque, affiche la date de l'instantané et le nombre de lignes de chaque
table (avec la minuterie, dans le journal). Vérifiez que la date est celle de l'heure précédant la
vérification et que les nombres sont plausibles.

## Restaurer la base `talent`

Mesuré avec `deploy/test-restore-time.sh` sur un ordinateur portable (processeur ARM à 10 cœurs,
16 Go) très chargé, pour 100 000 opérations (base de 144 Mo, copie de 111 Mo) et un dépôt restic sur le
même disque : sauvegarde en 4 s, puis points 1 à 6 en une dizaine de secondes, dont 6 s de chargement,
avec les mêmes lignes et les mêmes soldes. Ni le téléchargement depuis un stockage distant, ni l'image
à télécharger et à démarrer, ni la préparation d'un serveur neuf ne sont comptés.

Ces commandes ne touchent que la base `talent` et les copies qu'elles en font : ni les autres bases,
ni le reste de l'instance. Lancez-les une par une, dans `/opt/talent`, et **arrêtez-vous à la
première erreur**. La restauration s'exécute avec le superutilisateur PostgreSQL : ne restaurez
qu'un instantané de votre propre dépôt.

**Sur un nouveau serveur** : recopiez les fichiers, remettez `.env` depuis votre copie, installez
restic (Sauvegardes, point 1), faites les étapes 4 et 5 de la première installation (pas l'étape 6),
puis recréez `backup.env` et `secrets/restic_password` (mode 600) depuis votre copie. Le `TALENT_IMAGE`
de votre copie de `.env` peut dater : mettez une image au moins aussi récente que celle qui tournait
au moment de l'instantané. Passez ensuite au point 1 ci-dessous.

**Retour arrière après une mise à jour** : remettez d'abord l'ancienne valeur de `TALENT_IMAGE`.

### 1. Arrêter les sauvegardes et l'application, choisir l'instantané

La minuterie et l'application restent arrêtées même après un redémarrage du serveur. Sur un nouveau
serveur, les erreurs « not loaded » ou « does not exist » de `systemctl` sont sans conséquence.

<!-- test: restore-stop -->
```sh
systemctl disable --now talent-backup.timer
systemctl stop talent-backup.service   # une sauvegarde en cours
rm -f restauration.dump                # reste d'un essai précédent
docker compose rm --stop --force talent &&
  ( set -a; . ./backup.env; set +a
    restic snapshots --tag talent )
```

Choisissez un instantané **d'avant l'incident** et notez son identifiant (colonne `ID`) :

```sh
SNAPSHOT=identifiant
```

### 2. Le télécharger

La base n'est pas encore touchée. Il faut de la place pour ce fichier et pour une seconde base :
lancez d'abord la commande d'espace de l'[étape 3 de la première
installation](#3-sauvegarder-toute-linstance-postgresql). Le fichier contient les données en clair.

<!-- test: restore-fetch -->
```sh
( set -a; . ./backup.env; set +a
  umask 077
  rm -f restauration.dump
  restic dump "${SNAPSHOT:?choisissez un instantané (point 1)}" talent.dump > restauration.dump &&
    docker exec -i "$PG_CONTAINER" pg_restore -l < restauration.dump > /dev/null &&
    echo "Instantané $SNAPSHOT téléchargé." ||
    { rm -f restauration.dump; echo "ÉCHEC du téléchargement : la base n'a pas été touchée." >&2; false; } )
```

### 3. Mettre la base actuelle de côté

Elle est renommée avec la date et l'heure, pas supprimée, et une base `talent` neuve, marquée « en
chargement », prend sa place. Notez le nom affiché : `talent_avant_…` pour une base avec des données,
`talent_vide_…` pour une base sans données (essai qui a échoué, serveur neuf). Si la base `talent` n'existe plus du tout,
passez au point 4. En cas d'erreur après l'affichage du nom, regardez la liste du point 7 : si ce nom y
figure, la base a bien été mise de côté.

<!-- test: restore-aside -->
```sh
( set -a; . ./.env; set +a
  [ -s restauration.dump ] || { echo "Pas de restauration.dump : reprenez le point 2." >&2; exit 1; }
  etat=$(docker exec "$POSTGRES_CONTAINER" psql -qtA -U "$POSTGRES_SUPERUSER" -d talent -c \
    "SELECT CASE WHEN to_regnamespace('talent') IS NULL OR shobj_description(oid, 'pg_database') = 'en chargement'
     THEN 'vide' ELSE 'avant' END FROM pg_database WHERE datname = current_database()") || exit 1
  nom="talent_${etat}_$(date +%Y%m%d_%H%M%S)"
  echo "Nom de mise de côté : $nom"
  docker exec -i "$POSTGRES_CONTAINER" psql -q -o /dev/null -v ON_ERROR_STOP=1 -v nom="$nom" \
    -U "$POSTGRES_SUPERUSER" -d postgres <<'SQL' && echo "Base mise de côté : $nom"
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'talent';
ALTER DATABASE talent RENAME TO :"nom";
CREATE DATABASE talent;
COMMENT ON DATABASE talent IS 'en chargement';
SQL
)
```

### 4. Donner ses droits à la base neuve

Relancez la commande de l'[étape 5 de la première installation](#5-créer-la-base-et-les-rôles)
(sans le `chown`).

### 5. Charger l'instantané

Tout ou rien : en cas d'erreur, la base reste vide. En cas de succès, la base est marquée
« rechargée », le fichier en clair est effacé et les nombres de lignes s'affichent.

<!-- test: restore-load -->
```sh
( set -a; . ./.env; set +a
  superuser_psql() { docker exec -i "$POSTGRES_CONTAINER" psql -qtA -F' ' -v ON_ERROR_STOP=1 -U "$POSTGRES_SUPERUSER" -d talent "$@"; }
  etat=$(superuser_psql -c "SELECT CASE WHEN to_regnamespace('talent') IS NULL THEN 'vide'
    WHEN shobj_description(oid, 'pg_database') = 'rechargée' THEN 'faite' ELSE 'occupée' END
    FROM pg_database WHERE datname = current_database()") || exit 1
  [ "$etat" != faite ] || [ -e restauration.dump ] ||
    { echo "Le chargement est déjà fait : passez au point 6."; exit 0; }
  [ -s restauration.dump ] || { echo "Pas de restauration.dump : reprenez le point 2." >&2; exit 1; }
  [ "$etat" = vide ] ||
    { echo "La base talent contient déjà des tables : reprenez au point 3. Rien n'a été modifié." >&2; exit 1; }
  superuser_psql -c "COMMENT ON DATABASE talent IS 'en chargement'" &&
    docker exec -i "$POSTGRES_CONTAINER" pg_restore --exit-on-error --single-transaction \
      -U "$POSTGRES_SUPERUSER" -d talent < restauration.dump &&
    superuser_psql -c "COMMENT ON DATABASE talent IS 'rechargée'" &&
    rm -f restauration.dump &&
    superuser_psql < sql/counts.sql ||
    { echo "ÉCHEC du chargement. L'ancienne base est intacte : voir Renoncer, plus bas." >&2; false; } )
```

### 6. Redémarrer et vérifier

Lancez la commande du point 4 de [Mettre à jour](#mettre-à-jour) (migration puis démarrage) et
vérifiez dans l'application. Puis réactivez la minuterie (sur un nouveau serveur, installez-la
d'abord : Sauvegardes, point 5) :

<!-- test: restore-timer -->
```sh
systemctl enable --now talent-backup.timer
```

**Tout est revenu à l'état de l'instantané**, les accès aussi : une session fermée, un droit ou une clé
d'accès retirés depuis sont de nouveau là. Prévenez les familles, pour qu'elles ressaisissent ce qui
manque et retirent à nouveau ce qui doit l'être.

### 7. Plus tard : supprimer une base mise de côté

Seulement quand tout est vérifié. Listez les bases mises de côté :

<!-- test: restore-list -->
```sh
( set -a; . ./.env; set +a
  docker exec -i "$POSTGRES_CONTAINER" psql -U "$POSTGRES_SUPERUSER" -d postgres <<'SQL'
SELECT datname AS base, pg_size_pretty(pg_database_size(datname)) AS taille,
  to_char(to_timestamp(right(datname, 15), 'YYYYMMDD_HH24MISS'), 'DD/MM/YYYY HH24:MI') AS "mise de côté le"
FROM pg_database WHERE datname ~ '^talent_(avant|vide|ecarte)_[0-9]{8}_[0-9]{6}$' ORDER BY right(datname, 15);
SQL
)
```

```sh
SUPPRIMER=nom_de_la_base
```

La commande est le seul endroit qui supprime une base. Elle refuse tout autre nom, et refuse si
`talent` n'est pas marquée « rechargée » (point 5 réussi, ou Renoncer) : la copie de côté serait
alors peut-être la seule.

<!-- test: restore-drop -->
```sh
( set -a; . ./.env; set +a
  printf '%s\n' "${SUPPRIMER:-}" | grep -Eqx 'talent_(avant|vide|ecarte)_[0-9]{8}_[0-9]{6}' ||
    { echo "SUPPRIMER doit être un nom de la liste. Rien n'a été supprimé." >&2; exit 1; }
  marque=$(docker exec "$POSTGRES_CONTAINER" psql -qtA -U "$POSTGRES_SUPERUSER" -d postgres -c \
    "SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname = 'talent'")
  [ "$marque" = rechargée ] ||
    { echo "La base talent n'est pas marquée « rechargée ». Rien n'a été supprimé." >&2; exit 1; }
  docker exec "$POSTGRES_CONTAINER" psql -q -v ON_ERROR_STOP=1 -U "$POSTGRES_SUPERUSER" -d postgres \
    -c "DROP DATABASE $SUPPRIMER" && echo "$SUPPRIMER supprimée." )
```

### Renoncer : reprendre une base mise de côté

**Si aucune base n'a été mise de côté** (abandon ou échec aux points 1 à 3, et rien de nouveau dans
la liste du point 7) : `rm -f
restauration.dump`, puis point 6.

Sinon, rien n'est supprimé : la base `talent` actuelle est à son tour mise de côté
(`talent_ecarte_…`), avec tout ce qui y a été saisi. Arrêtez d'abord comme au point 1, choisissez
une base `talent_avant_…` dans la liste du point 7, puis :

```sh
REPRENDRE=nom_de_la_base
```

<!-- test: restore-undo -->
```sh
( set -a; . ./.env; set +a
  printf '%s\n' "${REPRENDRE:-}" | grep -Eqx 'talent_avant_[0-9]{8}_[0-9]{6}' ||
    { echo "REPRENDRE doit être un nom talent_avant_… de la liste. Rien n'a été modifié." >&2; exit 1; }
  ecarte="talent_ecarte_$(date +%Y%m%d_%H%M%S)"
  docker exec -i "$POSTGRES_CONTAINER" psql -q -o /dev/null -v ON_ERROR_STOP=1 -v nom="$REPRENDRE" \
    -v ecarte="$ecarte" -U "$POSTGRES_SUPERUSER" -d postgres <<'SQL' &&
BEGIN;
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = 'talent';
SELECT format('ALTER DATABASE talent RENAME TO %I', :'ecarte') FROM pg_database WHERE datname = 'talent' \gexec
ALTER DATABASE :"nom" RENAME TO talent;
COMMENT ON DATABASE talent IS 'rechargée';
COMMIT;
SQL
    rm -f restauration.dump && echo "$REPRENDRE est redevenue talent. Mise de côté : $ecarte" )
```

Puis redémarrez comme au point 6.

## Où sont les secrets

Dans `/opt/talent/secrets/` (dossier lisible par `root` seul), jamais dans Git :

| Fichier | Contenu | Propriétaire, mode | Monté dans |
| --- | --- | --- | --- |
| `app_url` | adresse du rôle `talent_app` | 65532, 400 | `talent` |
| `auth_url` | adresse du rôle `talent_auth` | 65532, 400 | `talent` |
| `owner_url` | adresse du rôle `talent_owner` | 65532, 400 | `talent-migrate` |
| `backup_password` | mot de passe de `talent_backup` | root, 600 | aucun |
| `restic_password` | chiffrement des sauvegardes, **à copier hors du serveur** | root, 600 | aucun |

Compose monte ces fichiers tels quels : avec un autre propriétaire ou mode, le conteneur ne peut
pas les lire (`permission denied`). `.env` ne contient aucun secret. `backup.env` (root, 600) contient
les identifiants du stockage et l'adresse de surveillance : **à copier hors du serveur**, avec `.env`.

## Mémoire

Le service `talent` est limité à 256 Mo (`mem_limit`), et Go vise à rester sous 200 Mo (`GOMEMLIMIT`). Au repos,
il en utilise environ 10 Mo. Surveillez la mémoire du serveur, surtout s'il n'a pas de swap :

```sh
docker stats --no-stream
free -h
```
