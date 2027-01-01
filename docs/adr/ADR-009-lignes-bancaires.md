# ADR-009 : les lignes de la banque sont des preuves

## Statut

Acceptée.

## Contexte

Une opération saisie à la main et la même opération sur un relevé ne doivent compter qu'une fois. Ce que
la banque a écrit ne doit pas se perdre quand on corrige une saisie.

## Décision

Chaque ligne lue est gardée telle quelle et n'est jamais modifiée. Elle est reliée à une ou plusieurs
opérations par des montants attribués. Un aperçu montre tout avant d'écrire, et l'import s'écrit en une
fois ou pas du tout. Une empreinte reconnaît une ligne déjà importée. Le fichier d'origine n'est pas gardé.

## Conséquences

- Bien : on peut toujours voir le texte de la banque, réimporter sans doublon et annuler un import entier.
- Moins bien : une opération reliée garde son montant et son compte, et ne se supprime pas ; pour la
  libérer, il faut la détacher de la banque ou annuler tout l'import. Relire un fichier demande de le redemander à la banque.

## Alternatives écartées

- Écrire directement les opérations du fichier : ni preuve, ni rapprochement avec la saisie.
- Garder le fichier d'origine chiffré : une clé et une purge à gérer pour peu d'usage.
