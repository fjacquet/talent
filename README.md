# Talent

**Le budget de la famille, en plusieurs devises, sur votre propre serveur.** Sur téléphone comme sur ordinateur, même
sans réseau.

*Talent is a self-hosted, multi-currency family budget app. The documentation is in French; the interface is in French,
English, German and Italian.*

[![Version](https://img.shields.io/github/v/release/fjacquet/talent?label=version&color=0f5c4b)](https://github.com/fjacquet/talent/releases/latest)
[![CI](https://github.com/fjacquet/talent/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/fjacquet/talent/actions/workflows/ci.yml)
[![Guide en ligne](https://img.shields.io/badge/guide-en%20ligne-0f5c4b)](https://fjacquet.github.io/talent/)
[![Langues : français, anglais, allemand, italien](https://img.shields.io/badge/langues-fr%20%7C%20en%20%7C%20de%20%7C%20it-0f5c4b)](docs/utiliser.md#langue)
[![Licence : MIT](https://img.shields.io/badge/licence-MIT-0f5c4b)](LICENSE)
[![Image Docker : amd64 et arm64](https://img.shields.io/badge/image-amd64%20%7C%20arm64-2496ed?logo=docker&logoColor=white)](https://github.com/fjacquet/talent/pkgs/container/talent)
[![PostgreSQL 18](https://img.shields.io/badge/PostgreSQL-18-4169e1?logo=postgresql&logoColor=white)](deploy/README.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/accueil-sombre.webp">
  <img src="docs/images/accueil.webp" alt="L'accueil de Talent sur un ordinateur : la situation par devise, le reste à vivre, la bourse, les dépenses du mois et ce qui vient">
</picture>

<p align="center">
  <img src="docs/images/accueil-telephone.webp" width="30%" alt="L'accueil sur un téléphone">
  <img src="docs/images/saisie-telephone.webp" width="30%" alt="La saisie d'une dépense sur un téléphone">
  <img src="docs/images/reste-a-vivre-telephone.webp" width="30%" alt="Le reste à vivre, avec son calcul">
</p>

*Les captures montrent la famille fictive de la démonstration.*

## L'essayer en deux minutes

Avec Docker, depuis ce dossier :

```sh
docker compose up --build --wait
```

Ouvrez <http://localhost:8080> et entrez dans une famille fictive déjà remplie, sans vous inscrire. Pour arrêter et tout
effacer : `docker compose down --volumes`. C'est un bac à sable : ses mots de passe sont publics et rien n'y est sauvegardé.

## Ce que l'on peut faire

| | |
| --- | --- |
| **Tenir ses comptes** | Dépenses, revenus, virements et changes en plusieurs devises, « Défaire », [saisie sans réseau](docs/hors-ligne.md) |
| **Importer ses relevés** | Aperçu avant toute écriture, pas de doublon, [contrôle avec la banque](docs/controler.md) ([guide](docs/importer.md)) |
| **Prévoir** | [Reste à vivre](docs/utiliser.md#le-reste-à-vivre), [échéances et paiements réguliers](docs/echeances.md), solde minimal, « et si » |
| **Budgéter** | [Budgets, objectifs d'épargne et provisions](docs/budgets.md), [projets](docs/projets.md) |
| **Comprendre** | [Rapports](docs/rapports.md), courbes, Sankey, patrimoine net, bilan annuel |
| **Placer et emprunter** | [Titres et crypto](docs/titres.md) avec cours automatiques, [emprunts](docs/emprunts.md) et leur tableau |
| **En Suisse** | Factures QR, prévoyance, [dossier impôts](docs/impots.md) vaudois |
| **Partager** | Inviter sa famille et choisir, compte par compte, [ce que chacun voit](docs/partager.md) |
| **Repartir** | [Export complet](docs/export.md) dans un format documenté, reprise de l'historique d'une autre application |

<p align="center">
  <a href="docs/rapports.md"><img src="docs/images/rapports.webp" width="49%" alt="Les dépenses d'un mois par catégorie et leur diagramme de Sankey"></a>
  <a href="docs/budgets.md"><img src="docs/images/budgets.webp" width="49%" alt="Le budget du mois et ce qu'il faut mettre de côté"></a>
</p>

> **Avant la version 1.** Des écrans peuvent encore changer. Gardez vos relevés de banque et vérifiez vos sauvegardes.

## Ce que Talent promet

- **Plusieurs devises, sans faux chiffres.** 48 EUR restent 48 EUR. Un total par devise, jamais de conversion cachée,
  jamais de taux inventé.
- **Des comptes privés par défaut.** Chacun décide de ce qu'il partage, et avec qui. Un membre ne peut pas deviner qu'un
  compte privé existe, à [une exception près](docs/vie-privee.md#qui-peut-lire) pour un administrateur : les droits sont contrôlés deux fois, dans l'application puis dans PostgreSQL, ligne par ligne.
- **Le relevé de la banque fait foi.**
- **Pas de mouchard.** L'interface ne charge rien d'un autre site : ni police, ni script, ni mesure d'audience. Les
  journaux ne contiennent ni montant, ni libellé.

Talent lit et organise. Il ne fait aucun paiement et ne demande jamais d'identifiants bancaires.

**La personne qui héberge le serveur peut techniquement lire la base.** N'utilisez que le serveur de quelqu'un en qui vous
avez confiance.

## Ce qui sort du serveur

- **Cours automatiques** (`TALENT_QUOTES=off` les éteint). « Cours fournis par
  [Yahoo Finance](https://finance.yahoo.com/) » : le serveur lui envoie le texte cherché (symbole ou ISIN) et les symboles
  des titres suivis, avec une date, jamais une quantité, un montant ni un nom. L'ISIN ou le symbole d'un titre détenu sans
  cotation part de lui-même, pour la trouver. Un ISIN que Yahoo ne connaît pas est cherché
  dans l'annuaire public [OpenFIGI](https://www.openfigi.com/), qui ne reçoit que lui. Pour les marchés de l'accueil, il
  demande aussi, au plus une fois par jour, le SMI, le S&P 500 et le Bitcoin. Le service n'est pas officiel et Yahoo n'a
  aucun lien avec Talent.
- **Cours des monnaies** (le même réglage les éteint). Si quelqu'un choisit de voir sa situation dans une seule monnaie, le
  serveur télécharge le fichier public de la Banque centrale européenne, entier. Rien de vos comptes ne part.
- **Logos.** Le serveur visite un site pour y chercher un logo : celui que vous saisissez, celui de la banque d'un nouveau
  compte, ou ceux des commerçants quand vous les demandez.
- **Catégories proposées par une IA**, éteintes sans réglage. Le service reçoit sur demande le nom de commerçants payés par
  carte et les catégories de départ.
- **[Assistant IA](docs/assistant.md)**, éteint sans `TALENT_MCP=on`. Un assistant lit, sans rien modifier, ce que voit la
  personne qui lui a donné un jeton. Les réponses, montants compris, partent chez le service d'IA de cette personne.

Le détail est dans [Vie privée](docs/vie-privee.md).

## L'installer

Il faut un serveur avec Docker, Traefik et PostgreSQL 18. Le guide détaille l'installation, les mises à jour, les
sauvegardes et la restauration : [deploy/README.md](deploy/README.md).

## Documentation

Le [mode d'emploi](https://fjacquet.github.io/talent/) (dossier [docs/](docs/)), les
[questions fréquentes](docs/faq.md), le [document produit](docs/PRD.md) et les
[décisions d'architecture](docs/adr/index.md).

## Développer

[![Go](https://img.shields.io/github/go-mod/go-version/fjacquet/talent?logo=go&logoColor=white)](go.mod)
[![React](https://img.shields.io/github/package-json/dependency-version/fjacquet/talent/react?filename=web%2Fpackage.json&logo=react&label=React)](web/package.json)

Il faut la version de Go indiquée dans [go.mod](go.mod), Node 26, [uv](https://docs.astral.sh/uv/) (pour Semgrep) et Docker, qui sert aux tests de base de données.

```sh
cd web && npm ci && npx playwright install chromium && cd ..   # une seule fois
make hooks                                                      # une seule fois : lint et Semgrep avant chaque envoi
make check                                                      # toutes les vérifications
```

Le bac à sable de [compose.yaml](compose.yaml) construit Talent depuis ce dossier, avec sa propre base :

```sh
docker compose up --build --wait
docker compose exec talent /talent invite-space   # facultatif : lien pour s'inscrire soi-même
docker compose down                               # arrête ; ajoutez --volumes pour effacer les données
```

La famille fictive est le mode démonstration (`TALENT_DEMO: 1`), qu'un vrai serveur peut aussi offrir
([deploy/README.md](deploy/README.md#démonstration)). Qui
s'inscrit avec `invite-space` a sa propre famille, à côté. Les tests de `make check` n'y touchent pas : ils lancent leurs
propres bases jetables dans Docker. `web/shots.mjs` refait les captures de ce fichier et du guide.

Un binaire Go sert l'API et l'interface. Les choix d'architecture sont dans
[docs/adr/](docs/adr/index.md) et les commandes utiles dans [CLAUDE.md](CLAUDE.md).

## Licence

[MIT](LICENSE).
