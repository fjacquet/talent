# Interroger Talent avec un assistant IA

Un assistant qui sait parler le protocole **MCP**, comme Claude Code, peut répondre à vos questions sur
vos comptes : « combien avons-nous dépensé en courses ce mois-ci ? », « qu'est-ce qui sera débité
d'ici la fin du mois ? ».

!!! warning "Ce qui part"
    Les réponses de Talent, **montants compris**, partent chez le service d'IA que vous utilisez, avec
    les libellés, les noms des comptes et les notes utiles à la question. Ses conditions disent ce qu'il
    en garde.

L'accès est éteint tant que la personne qui héberge ne l'a pas allumé. La carte « Assistant IA (MCP) »
n'apparaît alors pas dans les réglages.

## Créer un jeton

1. Ouvrez **Réglages**, carte **Assistant IA (MCP)**, puis **Créer un jeton**.
2. Donnez-lui un nom, par exemple celui de l'ordinateur, et confirmez avec votre clé d'accès.
3. Copiez la commande affichée : **le jeton n'est montré qu'une fois**.

Pour Claude Code, la commande à taper dans un terminal est :

```sh
claude mcp add --transport http --scope user talent https://VOTRE-ADRESSE/mcp --header "Authorization: Bearer VOTRE-JETON"
```

Claude Code garde le jeton en clair dans son fichier de réglages, et le terminal dans son historique.
Protégez l'ordinateur, et retirez le jeton dès qu'il ne sert plus.

L'application web de Claude (claude.ai), ses applications mobiles et les autres services qui exigent une
connexion **OAuth** ne sont **pas pris en charge**.

## Ce que le jeton permet

- **Lire seulement** : comptes et soldes, opérations (100 au plus par réponse), dépenses par catégorie,
  tiers ou compte, budgets, évolution de la richesse, placements, échéances à venir. Rien ne s'écrit.
- **Vos droits, pas plus** : ce que vous ne voyez pas dans Talent, l'assistant ne le voit pas.
- **Une famille** : celle affichée quand vous créez le jeton.
- Rien n'est converti d'une monnaie à l'autre.

## Quand il cesse de marcher

Après 90 jours, quand vous le retirez, quand vous quittez la famille, quand la famille est supprimée,
quand votre compte disparaît ou quand vous récupérez votre accès avec un lien de la personne qui héberge.
Chacun peut avoir dix jetons à la fois. La liste dit quand chacun a servi pour la dernière fois.

## Les textes des opérations

Un libellé ou une note vient parfois d'un tiers, par exemple le texte d'un virement reçu. Talent les
transmet comme des données et le signale à l'assistant, mais ne peut pas garantir qu'un assistant ne s'y
laisse pas prendre. Méfiez-vous d'un assistant qui peut aussi agir ailleurs (courriel, achats).
