# Talent

[![CI](https://github.com/fjacquet/talent/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/fjacquet/talent/actions/workflows/ci.yml)
[![Documentation](https://github.com/fjacquet/talent/actions/workflows/docs.yml/badge.svg?branch=main)](https://github.com/fjacquet/talent/actions/workflows/docs.yml)
[![Version](https://img.shields.io/github/v/release/fjacquet/talent?label=version&color=0f5c4b)](https://github.com/fjacquet/talent/releases/latest)
[![Guide en ligne](https://img.shields.io/badge/guide-en%20ligne-0f5c4b)](https://fjacquet.github.io/talent/)
[![Licence : MIT](https://img.shields.io/badge/licence-MIT-yellow)](LICENSE)

[![Image Docker : amd64 et arm64](https://img.shields.io/badge/image-amd64%20%7C%20arm64-2496ed?logo=docker&logoColor=white)](https://github.com/fjacquet/talent/pkgs/container/talent)
[![Go](https://img.shields.io/github/go-mod/go-version/fjacquet/talent?logo=go&logoColor=white)](go.mod)
[![PostgreSQL 18](https://img.shields.io/badge/PostgreSQL-18-4169e1?logo=postgresql&logoColor=white)](deploy/README.md)
[![React](https://img.shields.io/github/package-json/dependency-version/fjacquet/talent/react?filename=web%2Fpackage.json&logo=react&label=React)](web/package.json)
[![Application installable, sans réseau](https://img.shields.io/badge/PWA-sans%20r%C3%A9seau-5a0fc8?logo=pwa&logoColor=white)](https://fjacquet.github.io/talent/hors-ligne/)

Budget familial en plusieurs devises, à installer sur son propre serveur et à utiliser depuis un
navigateur, sur téléphone comme sur ordinateur.

*Talent is a self-hosted, multi-currency family budget app. The documentation is in French; the
interface is in French, English, German and Italian.*

> **Avant la version 1.** Aujourd'hui, on peut s'inscrire par invitation, se connecter avec une clé
> d'accès et tenir ses comptes à l'écran : comptes en plusieurs devises avec leur logo, saisie,
> virements et changes, liste des opérations, gestion des conflits et « Défaire », import des relevés
> bancaires avec aperçu, contrôle avec la banque, rapports, export, invitation des membres de la famille et
> partage des comptes, avec l'application installée la lecture et la saisie sans réseau, et la
> reprise de l'historique d'une autre application, comptes de titres et de crypto avec
> positions, cours saisis ou automatiques, échéances, budgets, provisions, emprunts,
> prévision, courbes et Sankey, reste à vivre, paiements réguliers, remboursements attendus, prévoyance,
> dossier impôts vaudois et bilan annuel. Les écrans sont rangés en six espaces par métier, et l'interface
> existe en français, anglais, allemand et italien. Gardez vos relevés de banque et vérifiez vos sauvegardes.

> **Cours automatiques.** « Cours fournis par [Yahoo Finance](https://finance.yahoo.com/) » : le serveur
> lui envoie le texte cherché (symbole ou ISIN) et les symboles des titres que quelqu'un a choisi de suivre,
> avec une date, jamais une quantité, un montant ni un nom. Un ISIN que Yahoo ne connaît pas est cherché dans
> l'annuaire public [OpenFIGI](https://www.openfigi.com/), qui ne reçoit que lui. Pour les marchés de l'accueil, il lui demande aussi, au
> plus une fois par jour, le SMI, le S&P 500 et le Bitcoin. Le service n'est pas officiel et Yahoo n'a aucun lien avec
> Talent. `TALENT_QUOTES=off` l'éteint.

> **Catégories proposées (facultatif).** Si la personne qui héberge règle un service d'IA, il reçoit sur
> demande le nom de commerçants payés par carte et les catégories de départ : voir
> [Vie privée](docs/vie-privee.md). Sans réglage, rien ne lui est envoyé.

> **Assistant IA (facultatif).** Un serveur MCP, éteint sans `TALENT_MCP=on`, laisse un assistant lire ce que voit
> la personne qui lui a donné un jeton, sans rien modifier. Les réponses, montants compris, partent chez le
> service d'IA de cette personne : voir le [guide](docs/assistant.md).

## Ce que Talent veut faire

- **Plusieurs devises, sans faux chiffres.** 48 EUR restent 48 EUR. Un total par devise, jamais de
  conversion cachée, jamais de taux inventé.
- **Des comptes privés par défaut.** Chacun décide de ce qu'il partage, et avec qui. Un membre ne
  peut pas deviner qu'un compte privé existe.
- **Le relevé de la banque fait foi.** Import des relevés, sans doublon, avec un aperçu avant toute
  écriture.
- **Une saisie rapide**, même sans réseau.
- **Des données récupérables.** Export complet et format documenté.

Talent lit et organise. Il ne fait aucun paiement et ne demande jamais d'identifiants bancaires.

## Avancement

| Étape | Contenu | État |
| --- | --- | --- |
| Fondations | Serveur, base, interface installable, déploiement, sauvegarde | Terminé |
| Comptes | Connexion par clé d'accès, comptes, opérations, virements et changes | À l'écran |
| Imports | Relevés bancaires, rapprochement, catégories | À l’écran |
| Historique | Reprise des anciennes données, rapports, export | À l’écran |
| Partage | Invitations, partage et usage hors ligne | À l'écran |
| Échéances | Ce qui se répète, calendrier, solde minimal ([guide](docs/echeances.md)) | À l'écran |
| Budgets | Budgets, [objectifs d'épargne et provisions](docs/budgets.md) | À l'écran |
| Emprunts | Hypothèque et mensualité fixe, tableau des échéances ([guide](docs/emprunts.md)) | À l'écran |
| Titres | Titres et crypto, cours automatiques, imports ([guide](docs/titres.md)) | À l'écran |
| Suisse | Prévoyance, remboursements attendus, [dossier impôts](docs/impots.md) vaudois | À l'écran |
| Comprendre | [Reste à vivre](docs/utiliser.md#le-reste-à-vivre), [paiements réguliers](docs/echeances.md), « et si », bilan annuel | À l'écran |
| Courbes | Patrimoine, comptes, catégories, budgets, cours, et Sankey ([guide](docs/rapports.md)) | À l'écran |

## Confidentialité

- Les droits sur les comptes sont contrôlés deux fois, dans l'application puis dans
  PostgreSQL, ligne par ligne.
- L'interface ne charge rien d'un autre site : ni police, ni script, ni mesure d'audience.
- Les journaux ne contiennent ni montant, ni libellé.
- **La personne qui héberge le serveur peut techniquement lire la base.** N'utilisez que le serveur
  de quelqu'un en qui vous avez confiance.

## Documentation

Le mode d'emploi est sur <https://fjacquet.github.io/talent/> (dossier [docs/](docs/)), avec des
[questions fréquentes](docs/faq.md). Le projet : [document produit](docs/PRD.md) et
[décisions d'architecture](docs/adr/index.md).

## Installer

Il faut un serveur avec Docker, Traefik et PostgreSQL. Le guide détaille l'installation, les mises à
jour, les sauvegardes et la restauration : [deploy/README.md](deploy/README.md).

## Développer

Il faut Go 1.27.5, Node 26 et Docker, qui sert aux tests de base de données.

```sh
cd web && npm ci && npx playwright install chromium && cd ..   # une seule fois
make check                                                      # toutes les vérifications
```

Pour construire Talent depuis ce dossier et l'essayer sur <http://localhost:8080>, avec sa propre
base PostgreSQL, Docker suffit ([compose.yaml](compose.yaml)) :

```sh
docker compose up --build --wait
docker compose exec talent /talent invite-space   # facultatif : lien pour s'inscrire soi-même
docker compose down                               # arrête ; ajoutez --volumes pour effacer les données
```

La page d'accueil propose d'entrer dans une famille fictive déjà remplie, sans clé d'accès : c'est le
mode démonstration (`TALENT_DEMO: 1`), que Talent refuse ailleurs que sur `http://localhost`. Qui
s'inscrit avec `invite-space` a sa propre famille, à côté.

C'est un bac à sable : ses mots de passe sont publics et rien n'y est sauvegardé. Pour de vrais
comptes, suivez le guide d'installation. Les tests de `make check` n'y touchent pas : ils lancent
leurs propres bases jetables dans Docker.

Un binaire Go sert l'API et l'interface. Les choix d'architecture sont dans
[docs/adr/](docs/adr/index.md) et les commandes utiles dans [CLAUDE.md](CLAUDE.md).

## Licence

[MIT](LICENSE).
