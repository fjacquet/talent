# Lignes bancaires

## Trois objets distincts

| Objet | Contenu | Modifiable |
| --- | --- | --- |
| `import_row` | Ligne lue, décision proposée, raison, réponse de la personne | Jusqu'à la validation |
| `bank_line` | Preuve : compte, montant, dates, texte d'origine, empreinte | Jamais, sauf le montant d'un achat de crypto dont la banque comprenait les frais ([ADR-033](../adr/ADR-033-reconciliateur.md)) |
| `allocation` | Lien entre une ligne bancaire et une opération, avec son montant | Tant que rien n'est verrouillé |

Une correction change l'opération ou le lien, jamais la ligne bancaire ([ADR-009](../adr/ADR-009-lignes-bancaires.md)). Le fichier d'origine n'est pas gardé.

## Règles d'un lien

1. La ligne et l'opération ont le même compte et la même devise.
2. Pour une opération, les liens ont son signe et leur somme ne dépasse pas son montant.
3. Pour une ligne bancaire, le reste (montant moins liens) ne change jamais de signe.
4. Un import relie entièrement chaque ligne qu'il écrit.
5. Un relevé ne se valide qu'avec des restes nuls.

Une ligne peut donc couvrir plusieurs opérations, et une opération plusieurs lignes :

| | Op. −50 | Op. −70 | Op. −30 | Reste de la ligne |
| --- | ---: | ---: | ---: | ---: |
| Ligne −90 | −50 | −40 | | 0 |
| Ligne −60 | | −30 | −30 | 0 |

## Reconnaître une ligne déjà importée

L'empreinte est unique dans un compte.

| Source | Empreinte |
| --- | --- |
| Référence de la banque | `ref:1:<référence>` |
| Fichier sans référence, format connu | `row:1:<condensé>` de ce qui identifie la ligne. Pour Revolut : poche, devise, heure de début, montant, frais, solde et type |
| CSV dont on a indiqué les colonnes | `row:1:<condensé>:<rang>` de la date, du montant et du libellé |

- Le chiffre est la version de la règle. La changer demande une migration qui recalcule les empreintes.
- Une référence peut servir plusieurs fois : les lignes de même montant et de même jour sont reconnues d'abord, les autres prennent le premier rang libre.
- Deux formats d'un même compte n'ont pas d'empreinte commune : Talent demande, il ne suppose pas.

Quand rien ne distingue des lignes identiques, on compare leur nombre :

| Déjà dans le compte | Dans le fichier | Ajoutées |
| ---: | ---: | ---: |
| 0 | 2 | 2 |
| 2 | 2 | 0 |
| 1 | 3 | 2 |
| 2 | 1 | 0 |

**Limite** : si deux fichiers CSV coupent la même journée en deux, des lignes identiques peuvent passer pour des doublons. L'aperçu signale donc le premier et le dernier jour, et le relevé tranche.

## Choisir la décision

Dans cet ordre, pour chaque ligne :

1. Montant, date ou devise illisible : **refusée**, avec sa raison.
2. Non comptabilisée par la banque : **ignorée**.
3. Empreinte connue : **déjà présente**.
4. Opération du même compte et du même montant, sans lien, à trois jours près : une seule, **à relier** ; plusieurs, **à vérifier**.
5. Autre côté possible d'un virement, sur un compte où la personne a Édition : un seul côté attendu, **proposé** ; plusieurs, une simple opération de même montant, ou une ligne dont le nom connu ou la règle donne une catégorie, **à vérifier**.
6. Sinon : **nouvelle**.

- Une opération qui convient à deux lignes du fichier rend les deux « à vérifier ».
- Deux lignes d'un même fichier, de la même seconde, de montants opposés et sur deux comptes, vont ensemble avant toute recherche dans les comptes.
- Les deux côtés d'un change se reconnaissent à leur seconde, dans deux devises. Un versement vers un compte de titres aussi, à huit secondes près.
- Un achat ou une vente de crypto Revolut se relie à la ligne de banque de son instant. L'import écrit alors l'autre côté du virement dans le compte de crypto, sans ligne bancaire. Sans cette ligne, l'achat ou la vente est **ignoré**, jusqu'à ce que le fichier soit redonné ([ADR-032](../adr/ADR-032-virements-par-instant.md)).
- Un côté sans correspondance devient un virement incomplet, en attente de l'autre.

### Historique d'une autre application

Une opération reprise n'est pas une ligne bancaire : la marque `history_entry` la distingue, et les relevés s'y relient ensuite. Pour un même compte et un même montant, on relie d'abord les suites de même nombre à trois jours près, puis les dates égales. Toute autre ligne proche d'une opération reprise est demandée, même si celle-ci est déjà reliée.

## Relier après coup

`internal/ledger/reconcile` cherche les deux côtés d'un virement parmi les opérations déjà là, selon `entries.FitOf`. L'import garde sa propre recherche (`imports/decide.go`) et partage les jours et l'instant (`entries/pair.go`). Il propose et n'écrit rien de lui-même. Une paire n'est **sûre** que si ses deux côtés sont déjà des virements et qu'aucune autre ne convient.

## Valider

Dans une seule transaction :

1. Prendre le numéro d'ordre de la famille, qui fait attendre toute autre écriture.
2. Recalculer toutes les décisions. Si l'aperçu change, ne rien écrire et le montrer à jour.
3. Écrire opérations, lignes, liens et historique.

De deux imports simultanés du même fichier, le second attend, puis trouve les lignes « déjà présentes ». L'unicité de l'empreinte reste le dernier rempart.

## Après une liaison

| L'opération garde | Elle prend de la banque |
| --- | --- |
| Catégories, tiers, note, virement | Date comptable, date de valeur, et date d'opération si la banque la donne |

Le texte d'origine reste sur la ligne bancaire. Une ligne sans lien complet, après un détachement par exemple, attend dans les lignes à relier et bloque le relevé de sa période.

Annuler un import retire ses lignes et ses opérations, et remet comme avant celles qu'il avait reliées. Tout, ou rien.
