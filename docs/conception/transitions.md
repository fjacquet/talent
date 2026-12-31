# États et verrous

Les niveaux Lecture, Édition et Titulaire sont décrits dans [Droits et isolation](droits.md).

## États et libellés

Chaque dimension est enregistrée une seule fois. Le libellé se calcule ; il n'est jamais stocké.

| Dimension | Où | Valeurs |
| --- | --- | --- |
| État | `operation.state` | `planned`, `posted`, `cancelled` |
| Pointage | `operation.cleared_by`, `cleared_at` | Vide ou renseigné |
| Lien bancaire | Somme des [liaisons](allocations.md) | Aucun, partiel, complet |
| Relevé validé | `operation.statement_id` | Vide ou relevé |
| Virement | Nombre de côtés non annulés | Incomplet (1), complet (2) |

Le premier cas vrai donne le libellé :

| Libellé | Condition |
| --- | --- |
| Annulée | `state = cancelled` |
| Prévue | `state = planned` |
| Verrouillée | `statement_id` renseigné |
| Pointée | Pointage renseigné, à la main ou par un lien bancaire complet |
| Saisie | Tous les autres cas |

## Changer d'état

Chaque action exige Édition sur le compte et la bonne `version`.

| Action | De | Vers | Condition |
| --- | --- | --- | --- |
| Saisir | — | Saisie | Date au plus tard demain |
| Saisir au futur | — | Prévue | Date plus lointaine que demain |
| Confirmer | Prévue | Saisie | Date au plus tard demain |
| Pointer | Saisie | Pointée | Aucune |
| Dépointer | Pointée | Saisie | Aucun lien bancaire |
| Relier | Saisie, Prévue | Pointée | Lien complet ; voir [Lignes bancaires](allocations.md) |
| Annuler | Saisie, Prévue | Annulée | Ni pointée, ni reliée |
| Rétablir | Annulée | Saisie, Prévue | L'autre côté d'un virement le permet encore |
| Supprimer | Saisie, Prévue, Annulée | — | Ni pointée, ni reliée |

- « Demain » suit le fuseau de la famille. Ce jour de marge couvre un téléphone mal réglé ou à l'étranger.
- Confirmer un côté d'un virement prévu confirme l'autre, pour qui a Édition sur les deux comptes.
- L'identifiant d'une opération supprimée ne resert pas : un envoi tardif d'un appareil reçoit la réponse 410.

### Champs modifiables

| Champ | Saisie ou prévue | Entièrement reliée | Verrouillée |
| --- | --- | --- | --- |
| Montant | Oui | Non | Non |
| Compte | Oui, de même devise | Non | Non |
| Date d'opération | Oui | Oui | Non |
| Date comptable, date de valeur | Oui | Non | Non |
| Catégories, à somme égale | Oui | Oui | Oui |
| Tiers, note, projet | Oui | Oui | Oui |

Un montant ne change jamais de devise : on supprime et on ressaisit.

## Virements

- Chaque côté suit seul ses états. L'un peut être verrouillé quand l'autre est encore saisi.
- Changer le montant d'un virement complet passe par les deux côtés, dans la même transaction, et exige Édition sur les deux comptes. Aucun des deux ne doit être pointé ni verrouillé.
- Rompre le lien fait de chaque côté un virement incomplet, sans changer de montant.
- Supprimer un côté supprime aussi l'autre, sauf s'il est relié, verrouillé ou hors de portée : il reste alors, en attente.
- Changer de compte un côté de virement exige Édition sur les deux comptes.
- Le montant envoyé comprend les frais. Changer seulement les frais garde ce montant.
- Chaque côté a sa note : celle d'un compte privé n'est jamais lue depuis le compte partagé.
- Un refus dû à un côté caché reçoit un message général.

## Relevés

| Action | De | Vers | Droit | Condition |
| --- | --- | --- | --- | --- |
| Ouvrir | — | Brouillon | Édition | Un seul brouillon par compte |
| Valider | Brouillon | Validé | Édition | Écart nul, aucune liaison partielle, aucune ligne bancaire de la période sans opération |
| Déverrouiller | Validé | Brouillon | Titulaire | Relevé le plus récent du compte |
| Abandonner | Brouillon | — | Édition | Aucune |

- Un relevé validé verrouille les opérations cochées ([ADR-010](../adr/ADR-010-releves-verrouilles.md)).
- Le brouillon propose les opérations comptabilisées qui ne sont dans aucun relevé, jusqu'à sa date de fin. Une opération oubliée d'un mois antérieur y figure donc.
- Une opération dont la **date comptable** tombe dans une période validée est refusée. Avec la seule **date d'opération** dans cette période, elle est acceptée : la banque la comptabilisera plus tard.
- L'écart ne devient une opération d'ajustement que sur demande.
- Une opération est refusée si sa date comptable précède l'ouverture du compte. Après un relevé validé, la date d'ouverture ne peut plus que reculer.

## Défaire

Chaque action porte un identifiant commun à toutes ses lignes d'historique, avec les valeurs avant et après.

1. Relire l'action et les objets qu'elle a touchés.
2. Vérifier que chacun est resté tel que l'action l'a laissé, que l'auteur a toujours ses droits et que rien n'est verrouillé.
3. Montrer les conséquences.
4. Remettre les valeurs d'avant dans une seule transaction, comme une nouvelle action.

Un seul échec bloque tout. Une exception : défaire une **fusion** remet seulement ce qui est encore là où elle l'a mis, et l'écran le dit toujours. Un refus apprendrait à l'auteur que d'autres ont des opérations qu'il ne voit pas.

La validation d'un relevé ne se défait pas ainsi : on le déverrouille.

## Historique

`change_log` garde l'action, l'objet, son compte, l'auteur, la date et les valeurs avant et après.

- Une ligne liée à un compte n'est visible que de ceux qui lisent ce compte.
- Le numéro d'ordre vient de `space.last_seq`, pris au début de chaque écriture : les numéros apparaissent toujours dans l'ordre.
- Ce numéro ne sort jamais de la base, car il permettrait de compter ce que font les autres. L'API désigne une action par `action_ref`, un identifiant aléatoire.
