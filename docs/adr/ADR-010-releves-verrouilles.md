# ADR-010 : un relevé validé verrouille

## Statut

Acceptée.

## Contexte

Un mois vérifié avec la banque doit rester juste.

## Décision

On coche les opérations d'un relevé, et il ne se valide qu'avec un écart nul et des lignes bancaires
entièrement reliées. La validation verrouille le montant, le compte et les dates ; la catégorie, le tiers
et la note restent libres. La base vérifie la règle elle aussi. Seul un titulaire déverrouille, en
commençant par le relevé le plus récent.

## Conséquences

- Bien : un solde vérifié ne change pas sans un geste enregistré dans l'historique.
- Moins bien : corriger un mois ancien oblige à déverrouiller tous les suivants ; une opération oubliée dans
  une période vérifiée demande de la dater après ou de déverrouiller.

## Alternatives écartées

- Un simple pointage sans verrou : un mois juste peut redevenir faux sans bruit.
- Un ajustement automatique de l'écart : il cacherait l'erreur.
