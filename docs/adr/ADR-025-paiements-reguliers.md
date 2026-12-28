# ADR-025 : les paiements réguliers sont trouvés dans l'historique, par une règle simple

## Statut

Acceptée.

## Contexte

Un abonnement saisi ou importé mois après mois n'est pas dans les échéances. Ceux que l'on ne voit plus
sont justement ceux qu'on oublie de marquer. La question est : « qu'est-ce qui part tout seul ? ».

## Décision

Les paiements qui reviennent se trouvent à chaque lecture dans les comptes que la personne lit : même
compte, même tiers, montants à 25 % près du précédent, écarts d'un mois (25 à 35 jours, trois paiements),
d'un trimestre (80 à 100 jours, trois) ou d'une année (350 à 380 jours, deux). Les virements, les titres et
ce qu'une échéance couvre n'en font pas partie. Une suite au milieu de laquelle le même tiers a reçu
d'autres sommes semblables est une boutique fréquentée, pas un abonnement. Deux rythmes sans paiement et
elle quitte la liste. Rien n'est stocké, sauf ce qu'une personne ne veut plus voir proposé, pour elle
seule. Rien ne sort du serveur.

## Conséquences

- Bien : un import corrigé corrige la liste.
- Bien : un membre qui ne lit pas un compte n'en apprend rien.
- Moins bien : un paiement d'un montant qui varie beaucoup, ou d'un jour très irrégulier, n'est pas trouvé.
- Moins bien : un achat unique du même montant chez le même tiers cache l'abonnement tant qu'il se trouve
  entre ses paiements.

## Alternatives écartées

- Les marquer à la main.
- Demander à une IA : des libellés sortiraient du serveur.
