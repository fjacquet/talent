# ADR-021 : un assistant personnel lit, avec les droits de la personne

## Statut

Acceptée.

## Contexte

Une personne veut interroger ses comptes avec son propre assistant d'IA. Le protocole MCP est celui que ces
assistants parlent.

## Décision

L'adresse `/mcp` répond à quelques questions, en lecture seule. Elle est éteinte sans `TALENT_MCP=on`. On y
entre avec un jeton personnel, créé avec la clé d'accès, valable 90 jours et pour une seule famille. Les
réponses passent par les mêmes fonctions du grand livre que l'interface, avec les droits de la personne
(ADR-003).

## Conséquences

- Bien : ce que la personne ne voit pas dans Talent, l'assistant ne le voit pas. Rien ne s'écrit.
- Bien : le jeton se retire à tout moment ; le serveur n'en garde que l'empreinte.
- Ici, montants et libellés sortent, vers le service que la personne a choisi. C'est la seule exception, et
  l'écran le dit avant de créer le jeton.
- Un libellé peut venir d'un tiers : il est transmis comme une donnée, sans garantie qu'un assistant ne s'y
  laisse pas prendre.
- Moins bien : les assistants qui exigent OAuth ne sont pas pris en charge.

## Alternatives écartées

- Des outils qui écrivent : pas encore décidé ; une écriture devrait attendre la validation de la personne.
- Un assistant dans Talent : le serveur enverrait lui-même les comptes d'une famille à un service.
