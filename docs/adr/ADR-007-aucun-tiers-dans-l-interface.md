# ADR-007 : aucune ressource d'un autre site

## Statut

Acceptée.

## Contexte

Une ressource chargée ailleurs révèle qui utilise l'application, et un script tiers peut lire l'écran.

## Décision

La politique est `default-src 'self'` : ni police, ni script, ni mesure d'audience d'un autre site, et
aucun script écrit dans la page. Depuis la version 0.10, les scripts peuvent aussi compiler du WebAssembly venu de
Talent ([ADR-018](ADR-018-factures-qr.md)). Icônes et liste des banques viennent avec
l'application.

## Conséquences

- Bien : une injection dans la page a beaucoup moins de prise ; aucun tiers ne suit l'usage.
- Moins bien : certaines bibliothèques sont inutilisables ou à contourner (les dialogues sont ceux du
  navigateur) ; les logos doivent passer par le serveur.

## Alternatives écartées

- Une politique ouverte à quelques hébergeurs de fichiers : la protection s'y perd.
- Un assouplissement pour les styles ou scripts en ligne : même raison.
