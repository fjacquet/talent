# ADR-012 : noms connus communs à la famille

## Statut

Remplacée par l'[ADR-035](ADR-035-noms-appris.md) : la liste apprend désormais des classements faits à la main. Le reste, la famille de
noms et l'ordre, vaut toujours.

## Contexte

Proposer une catégorie évite du travail. Mais un nom appris d'une saisie pourrait révéler un compte privé
aux autres membres.

## Décision

La liste des noms connus est commune à la famille et ne change que par un geste voulu : l'ajout à la main
ou l'import de fichiers. Ni une saisie ni un import de relevé ne l'alimentent. La proposition tirée de vos
dernières opérations ne regarde que celles que vous voyez. Un tiers reste privé tant qu'il ne sert pas sur
un compte lu par une autre personne.

Un nom jamais vu prend la catégorie de sa famille : les noms connus qui commencent pareil, au moins trois,
d'accord à 90 %. Elle est déduite à la lecture de cette seule liste, jamais des opérations. Un nom exact
passe avant, un mot-clé après.

## Conséquences

- Bien : aucune fuite par les suggestions.
- Bien : une nouvelle succursale n'a pas besoin de sa ligne.
- Moins bien : la liste ne s'enrichit pas seule.

## Alternatives écartées

- Apprendre de chaque saisie : révèle les comptes privés.
- Une liste de marques écrite à la main : à tenir à jour, et une marque ne dit pas toujours la catégorie.
- Une liste par personne seulement : chacun referait le même travail.
