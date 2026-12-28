# ADR-020 : une IA peut proposer des catégories, sur des noms seulement

## Statut

Acceptée.

## Contexte

Au premier import, beaucoup de commerçants n'ont pas de catégorie. Les listes de Talent n'en connaissent
qu'une partie.

## Décision

La personne qui héberge peut relier Talent à un service compatible avec l'interface d'OpenAI. C'est éteint
sans `TALENT_AI_KEY_FILE`. Seuls partent des noms de commerçants, pris dans des achats par carte, et les noms
des catégories de départ.

## Conséquences

- Bien : aucune personne, aucun virement, aucun montant ne sort.
- Bien : le service se choisit, y compris un modèle sur le réseau privé.
- La réponse n'est pas de confiance : seule une catégorie de la liste est gardée, et la personne confirme.
- Moins bien : le service apprend quels commerçants la famille fréquente, sans savoir laquelle.

## Alternatives écartées

- Envoyer les opérations entières : meilleures propositions, mais les comptes sortiraient.
- Un service fixé dans le code : la personne qui héberge doit pouvoir choisir ou refuser.
