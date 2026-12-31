# ADR-033 : relier les virements après coup, sur proposition

## Statut

Acceptée le 31 décembre 2026, avec la version 0.22.

## Contexte

Un import relie un virement à ce qui est déjà là. Deux côtés entrés sans se reconnaître restaient une dépense et un revenu,
ou deux attentes, sans rien pour les retrouver. Les achats de crypto importés avant la version 0.21 comptaient leur argent
deux fois.

## Décision

Talent cherche ces paires à la lecture et les propose dans « À faire ». Rien n'est écrit sans un geste. Les règles sont
celles de l'import : mêmes jours, même façon de comparer deux instants. Chacun garde sa recherche, car l'import compare un
fichier aux comptes, et ceci les comptes entre eux. Une paire est sûre quand ses deux côtés sont déjà des virements et qu'aucune
autre ne convient ; les sûres se relient en une action, que « Défaire » reprend entière. Un refus est retenu, pour la seule
personne qui l'a dit.

Pour un achat de crypto dont la banque comprenait les frais, le coût est corrigé. La ligne bancaire importée reçoit alors le
montant de la banque et garde son empreinte, pour que le fichier reste reconnu. C'est la seule exception à l'ADR-009 ;
l'historique garde l'ancien montant.

## Conséquences

- Bien : l'ordre des fichiers et les anciens imports se réparent sans rien annuler.
- Bien : une dépense réelle ne devient jamais un virement sans qu'on l'ait dit.
- Moins bien : une dépense et un revenu de même montant, sans rapport, sont proposés une fois.
- Moins bien : un refus n'est pas dans l'export ; après une restauration, la paire est proposée à nouveau.
- Moins bien : une règle de paire qui change est à revoir aux deux endroits (`entries/pair.go`, `imports/decide.go`).
- Moins bien : la liste est recalculée à chaque lecture de « À faire ».

## Alternatives écartées

- Relier les paires sûres après chaque import : d'anciennes opérations changeraient sans qu'on le demande.
- Annuler et refaire l'import : perd les catégories et les notes ajoutées depuis.
