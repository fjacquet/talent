# Exporter ses données

Réglages, « Exporter mes données » : la notice et les titres des colonnes CSV sont dans la
[langue](utiliser.md#langue) de l'application. Talent redemande la clé d'accès puis envoie un fichier ZIP au
navigateur. Il contient **ce que vous voyez**, et rien d'autre. Tout y est en clair : gardez-le en
lieu sûr. Un téléchargement interrompu donne un fichier qui ne s'ouvre pas : recommencez.

| Fichier | Contenu |
| --- | --- |
| `LISEZMOI.txt` | Une notice dans votre langue. |
| `talent.json` | Toutes les données, décrites ci-dessous. |
| `comptes/<nom>.csv` | Les opérations de chaque compte que vous lisez. UTF-8 avec BOM, séparateur `;`, colonnes : date, bénéficiaire, catégorie, note, montant, devise, état, virement vers. Un texte qui commence par `=`, `+`, `-`, `@`, une tabulation ou un retour à la ligne est précédé d'une apostrophe, pour qu'un tableur n'y voie pas une formule. Plusieurs catégories sont séparées par ` + `. |
| `logos/<id>.png`, `sites/<empreinte>.png` | Les images des comptes, des tiers et des commerçants. |

## `talent.json`, version 1

Les montants sont `{"amount": "-48.20", "currency": "CHF"}`, toujours en texte. Les jours sont
`AAAA-MM-JJ`, les instants en UTC (RFC 3339). Les identifiants sont des UUID. Un champ sans valeur
est absent.

| Champ | Contenu |
| --- | --- |
| `format`, `version` | `"talent-export"`, `1`. |
| `exported_at`, `exported_by` | Quand, et par quel membre. |
| `family` | `id`, `name`, `timezone`. |
| `members[]` | `id`, `name`, `role` (`admin` ou `member`). |
| `former_members[]` | Ceux qui ont quitté la famille et que l'historique nomme : `id`, `name`. |
| `categories[]` | `id`, `name`, `sense` (`expense`, `income`, `both`), `parent_id`, `icon`, `color`, `tax` (rubrique choisie pour le dossier impôts, `none` : aucune), `fixed` (dépense fixe, telle que choisie), `shops` et `people` (guident la recherche des logos). |
| `projects[]` | Les projets de la famille : `id`, `name`, `amount` (montant prévu), `closed_at` (terminé). |
| `payee_aliases[]` | Les alias de la famille : `id`, `name`, `starts` (débuts, sans majuscules, accents ni signes), `category_id`. |
| `known_labels[]` | Noms connus : `kind` (`name` ou `word`), `sense`, `label`, `category_id`, `position` (entre deux mots trouvés, le plus petit l'emporte). |
| `label_once[]` | Classements faits « une seule fois », qui ne sont plus proposés : `sense`, `label`, `category_id`. |
| `known_sites[]` | Sites des commerçants : `label`, `site` (absent : refusé), `file` (le logo dans le ZIP). |
| `payees[]` | Tiers : `id`, `name`, `shared`, `logo`, `site_refused`, `merged_into` (un ancien nom, fusionné dans ce tiers, qui y mène toujours). |
| `accounts[]` | Voir ci-dessous. |
| `imports[]` | Vos imports : `id`, `file_name`, `format`, `file_hash` (SHA-256), `done_at`, `rows` (nombre de lignes par sort : `new`, `link`, `known`, `ignored`, `rejected`, `check`), `action_ref` (son action dans l'historique). |
| `holdings[]`, `trades[]`, `prices[]`, `quotes[]`, `quote_splits[]` | Titres des comptes que vous lisez : voir ci-dessous. |
| `statements[]` | Contrôles avec la banque des comptes que vous lisez : `id`, `account_id`, `state` (`draft`, `done`), `from`, `to`, `opening`, `closing`, `author`, `done_at`, `author_done`, `ticks[]` (`operation_id`, `ticked`). Les opérations d'un relevé validé portent son `statement_id`. |
| `operations[]` | Voir ci-dessous. |
| `bank_lines[]` | Lignes de banque des comptes que vous lisez : `id`, `account_id`, `import_id` (seulement pour vos imports), `amount`, `operated_on`, `booked_on`, `value_on`, `at` (heure du fichier, sans fuseau), `text`, `payee`, `original`, `printed_rate`, `balance`, `fingerprint` (évite d'importer deux fois), `source` (le genre de fichier). |
| `history_entries[]` | Les opérations reprises d'une autre application, sur les comptes que vous lisez : `operation_id`, `account_id`, `import_id` (seulement pour vos imports), `fingerprint` (évite de reprendre deux fois). |
| `budgets[]` | Budgets que vous voyez : `id`, `owner_id`, `name`, `currency`, `account_ids`, `shared_with` (pour vos budgets), `lines[]` (`id`, `category_id` absent pour les autres catégories, `side` (`spent`, `received`), `every`, `unit` (`week`, `month`, `year`), `starts_on`, `ends_on`, `carry`, `amounts[]` : `from_on`, `amount`). Ce qui est dépensé n'y est pas : il se calcule. |
| `goals[]` | Vos objectifs d'épargne : `id`, `name`, `account_id`, `target`, `due_on`, `set_aside` (mis de côté pour cet objectif, absent sans montant), `raised` et `raised_on` (mis de côté dans le mois de cette date). Une provision ajoute `every_months`, `due_anchor` (la date choisie) et `set_on` (dernier effort mis de côté). |
| `loans[]` | Les emprunts des comptes que vous lisez : `account_id`, `kind` (`fixed` ou `interest`), `every_months`, `first_on`, `instalments`, `insurance`, `rates` (`from_on`, `rate`, `repayment`), `interest_category_id`, `insurance_category_id`, `paying_account_id` (si vous voyez ce compte) et `records` (`day`, `arrival_id`, `expense_id` : les opérations qui ont enregistré une échéance). |
| `claims[]` | Les dépenses à vous faire rembourser, des comptes que vous lisez : `operation_id`, `account_id`, `amount`, `from_payee_id` (qui rembourse, si vous voyez ce tiers), `closed_at` (plus rien n'est attendu) et `parts` (`refund_id`, `account_id`, `amount` : les entrées d'argent reliées, des comptes que vous lisez). |
| `saved_reports[]` | Vos rapports enregistrés : `id`, `name`, `period` (`month`, `quarter`, `year`, `free`), `back` (période relative : 0 celle en cours, 1 la précédente) ou `from` et `to` (dates fixes), `side`, `by`, `compare`, `account_ids` (absent : tous les comptes). |
| `import_rules[]` | Vos règles d’import, la première gagne : `id`, `text` (le libellé contient), `sense` (`expense`, `income`), `min`, `max` (montant sans signe), `account_id`, `payee`, `category_id`, `excluded` (hors rapports et budgets). |
| `allocations[]` | Liens entre lignes de banque et opérations : `line_id`, `operation_id`, `account_id`, `amount`, `method` (`import`, `manual`), `author`, `at`. |
| `schedules[]` | Les échéances que vous voyez : compte (et second compte d'un virement), modèle, rythme (`every`, `unit`, `start`, `until`, `count`), tolérance, confirmation automatique, rappel, et `occurrences[]`, les jours déjà écrits avec leur opération. À la reprise, les échéances d'une autre personne sont « à reprendre ». |
| `ignored_regulars[]` | Les paiements réguliers que vous ne voulez plus voir proposés : `account_id`, `payee_id`. |
| `history[]` | L'historique que vous voyez, du plus ancien au plus récent. Voir ci-dessous. |

**Compte** : `id`, `name`, `type` (`current`, `savings`, `cash`, `card`, `asset`, `invest`, `loan`), `currency`,
`closed`, `pension` (`2` ou `3a`, sur un compte de prévoyance), `closed_at` (à partir du droit `read`), `level` (votre droit : `balance`, `read`, `edit`, `holder`), `balance` (calculé), `iban`,
`note`, `opening_balance`, `opening_date`, `group`, `position`, `hidden`, `in_total`, `minimum` (votre
rangement), `logo`, `rights[]` (`user_id`, `level` ; les vôtres, et tous ceux des comptes dont vous
êtes titulaire), et pour un compte de titres `values[]` (la valeur des positions, par devise de cotation)
et `unpriced[]` (ce qui n'a pas de cours : `currency`, `name` à partir du droit `read`). Avec le droit
`balance`, ni IBAN, ni note, ni ouverture, ni opérations.

**`logo`** : `id`, `file` (le chemin dans le ZIP), `site` (d'où vient l'image, s'il est connu).

**Opération** : `id`, `account_id`, `amount`, `operated_on`, `booked_on`, `value_on`, `payee`,
`payee_id`, `note`, `project_id`, `original` (montant dans la devise d'origine), `printed_rate`, `state`
(`planned`, `posted`, `cancelled`), `status` (le libellé qui s'en déduit), `cleared_by`, `cleared_at`,
`statement_id`, `created_by`, `version`, `splits[]` et `transfer`.

- `splits[]` : `id`, `kind` (`category`, `transfer`, `adjustment`, `trade`), `category_id`, `transfer_id`,
  `amount`, `refund`, `note`, `excluded` (hors des rapports et des budgets), `budget_shift` (-1 ou 1 : comptée dans la période de budget précédente ou suivante). La somme des lignes est le montant de l'opération.
- `transfer` : `id` (commun aux deux côtés), `state` (`complete`, `awaiting`), `counterpart`
  (l'identifiant de l'autre compte, `not_shared` ou `awaited`), `counterpart_amount`, `rate`.
  L'autre côté n'est dit que si vous lisez son compte.

**Titres** : `holdings[]` donne `id`, `account_id`, `name`, `symbol`, `isin`, `nature` (`security`,
`crypto`), `currency` (de cotation), `quote_symbol` (le symbole confirmé chez Yahoo Finance ;
`-` : pas de cours). `trades[]`, les mouvements : `id`, `holding_id`, `account_id`,
`day`, `kind` (`buy`, `sell`, `dividend`, `split`, `in`, `out`, `reward`, `fee`), `quantity`, `per`
(division : `per` anciennes unités deviennent `quantity`), `amount` (avant frais), `fee` (pour un
dividende, l'impôt retenu), `operation_id` (l'opération qui porte l'argent), `swap_id` (commun aux deux
côtés d'un échange), `cancelled`, `version`, `entered`. `prices[]` : `holding_id`, `account_id`, `day`,
`price`, `source` (`manual`, `file`). `quotes[]`, les cours automatiques : `holding_id`, `account_id`,
`day`, `price`, `currency` (celle de la cotation). `quote_splits[]`, les divisions annoncées :
`holding_id`, `account_id`, `day`, `numerator`, `denominator`, `dismissed` (masquée). Aucune position n'est écrite : elle se calcule des mouvements.

**Historique** : `at`, `author`, `object` (`operation`, `account`, `category`, `access`, ...),
`object_id`, `account_id`, `personal` (visible de vous seul), `action`, `action_ref` (commun aux
lignes d'une même action), `undo_of` (l'action défaite), `version`, `before`, `after`. Un `author`
absent de `members` a quitté la famille.

## Recréer une famille

La personne qui exploite un serveur Talent, **où ni cette famille ni aucune de ses
personnes n'existe**, peut la recréer à partir du ZIP. Une personne membre de deux familles ne peut
donc en reprendre qu'une sur un même serveur : le lien donnerait sinon accès au compte existant.

```sh
docker compose run --rm -T -v "$PWD/talent-export.zip:/tmp/export.zip:ro" talent import-export /tmp/export.zip
```

La reprise charge tout le fichier en mémoire : environ 160 Mo pour 20 000 opérations, 700 Mo pour
100 000. Le conteneur est limité à 256 Mo (`mem_limit` dans `compose.yaml`) : relevez cette limite le
temps de la commande pour une grande famille. Comptez deux minutes pour 100 000 opérations.

Après un échec, relancez la commande avec le **même** fichier : elle reprend où elle s'est arrêtée.
Avec un autre fichier, `talent drop-restoring <premier fichier>` retire d'abord ce qu'un essai a
laissé, tant que rien n'est écrit dans ses comptes.

La commande affiche un lien d'inscription à remettre à la personne qui a fait l'export : elle crée
sa clé d'accès et devient administratrice. C'est un lien de l'opérateur : l'historique de la famille en
garde la trace (`object` `recovery`). Ce qui revient : comptes, soldes, opérations, virements,
catégories, tiers, images, sites des commerçants, liens avec les lignes de banque, contrôles avec la
banque (un relevé validé revient validé, ses opérations verrouillées), imports et historique, avec leurs
dates.
Ce qui change :

- les autres membres ne sont que des noms, avec leurs droits mais sans clé d'accès ;
- on ne recrée que ce que la personne voyait : d'un virement dont elle ne voyait qu'un côté, l'autre
  moitié est « attendue » ; d'un compte dont elle ne voyait que le solde, il reste un compte ouvert à
  ce solde ; pour un compte de titres, la valeur des positions dans la devise du compte s'ajoute à ce
  solde, en argent ; les valeurs dans une autre devise restent dans le fichier et ne sont pas reprises,
  car rien n'est converti ;
- la personne devient titulaire de chacun de ces comptes ;
- les liens avec les lignes de banque sont datés du jour de la reprise ;
- un import repris ne peut plus être annulé ;
- les paires de « Virements à relier » et les alias que l'on avait refusés peuvent être proposés de nouveau ;
- une fusion de catégories ou de tiers faite avant ne peut plus être défaite : « Défaire » passe à
  l'action précédente ; une action qui portait une catégorie disparue dans la fusion n'est plus
  proposée ;
- les colonnes mémorisées pour un CSV sont à choisir de nouveau.
