# Grand livre

## Idée centrale

Une **opération** est un mouvement sur un seul compte, avec ses **lignes de ventilation**. La somme des lignes égale le montant de l'opération : la partie double est respectée par construction.

Un **virement** relie deux opérations, une par compte. Chaque côté est équilibré seul, dans sa devise ([ADR-004](../adr/ADR-004-virements.md)).

| Conséquence | Utilité |
| --- | --- |
| Un côté peut exister avant l'autre | Les fichiers des deux comptes arrivent dans n'importe quel ordre |
| Chaque côté a ses dates, son tiers, sa note et son état | L'un peut être vérifié avec la banque avant l'autre |
| Rien de commun ne porte d'information privée | Qui lit un seul compte ne voit que son côté |

## Tables

| Table | Contenu |
| --- | --- |
| `account` | Nom, type, devise, clôture. Visible dès le droit Solde |
| `account_private` | IBAN, note, solde et date d'ouverture. Visible dès le droit Lecture |
| `operation` | Compte, devise, montant signé, dates, montant d'origine, état, tiers, note, relevé, projet, version |
| `split` | Opération, montant signé, nature, catégorie ou virement, remboursement |
| `category` | Nom, sens (`expense`, `income`, `both`), parent |
| `currency` | Code, nombre de décimales |

- Il n'y a pas de table des virements : `split.transfer_id` est un identifiant commun aux deux côtés. Une table lisible par tous révélerait les virements privés.
- `split` répète le compte et la devise de son opération, garantis par clé étrangère. Les droits se contrôlent ainsi sans jointure.
- Le solde d'ouverture est une donnée du compte, pas une opération.

### Nature d'une ligne

| `kind` | Contrepartie | Dépense ou revenu |
| --- | --- | --- |
| `category` | Catégorie, ou « sans catégorie » si vide | Oui |
| `transfer` | Virement interne ou change | Non |
| `adjustment` | Écart de contrôle, écrit seulement sur demande | Non |
| `trade` | Mouvement de titres ou de crypto | Non |

La vue `posting` montre les deux côtés de chaque écriture, pour les contrôles. Elle porte `security_invoker = true` : sans cette option, elle contournerait les règles par ligne.

## Règles tenues par la base

1. L'opération est dans la devise de son compte.
2. Elle a au moins une ligne, et la somme des lignes égale son montant.
3. Un montant n'a pas plus de décimales que sa devise.
4. Elle a au moins une date, d'opération ou comptable.
5. Un virement complet a deux côtés non annulés, sur deux comptes, de signes opposés. Dans une même devise, les deux montants de virement s'annulent.
6. Compléter un virement exige le droit Édition sur les deux comptes.
7. Une opération verrouillée garde son montant, sa devise, son compte, ses dates et son état.

Qui annule ou détache son côté peut le remettre sans droit sur l'autre : l'historique prouve que cette opération était un côté de ce virement. La règle 5 reste vérifiée.

## Exemples

| Cas | Compte | Opération | Lignes |
| --- | --- | ---: | --- |
| Courses | Courant CHF | −120,00 | −120,00 Alimentation |
| Achat ventilé | Courant CHF | −100,00 | −60,00 Alimentation ; −40,00 Maison |
| Remboursement | Courant CHF | +30,00 | +30,00 Alimentation |
| Virement, départ | Courant CHF | −500,00 | −500,00 virement |
| Virement, arrivée | Commun CHF | +500,00 | +500,00 virement |
| Change, départ | Poche EUR | −1 000,00 | −995,00 virement ; −5,00 Frais |
| Change, arrivée | Poche USD | +1 080,00 | +1 080,00 virement |
| Achat de 48,00 EUR débité en CHF | Carte CHF | −45,60 | −45,60 Restaurants ; origine −48,00 EUR |
| Écart de contrôle | Espèces CHF | −3,20 | −3,20 ajustement |

Le taux d'un change n'est pas enregistré, sauf celui que la banque imprime : il se lit des deux montants de virement, ici 1 080,00 ÷ 995,00.

## Dates

| Colonne | Sens | Vide quand |
| --- | --- | --- |
| `operated_on` | Jour de l'achat ou du mouvement | La banque ne le donne pas et rien n'a été saisi |
| `booked_on` | Jour de comptabilisation | Opération saisie, pas encore reliée |
| `value_on` | Date de valeur | Inconnue |

- `op_date` : date d'opération, sinon date comptable. Elle sert aux rapports.
- `book_date` : date comptable, sinon date d'opération. Elle sert aux relevés.

## Soldes

Aucun solde n'est stocké. Tous excluent les opérations prévues et annulées.

| Solde | Calcul |
| --- | --- |
| Actuel | Ouverture + toutes les opérations comptabilisées |
| Pointé | Ouverture + opérations pointées ou verrouillées |
| À une date | Ouverture + opérations dont `op_date` est au plus cette date |

## Sommes sans double comptage

- **Dépenses et revenus** : les lignes `category`, par devise. Les virements en sont exclus par nature, leurs frais inclus.
- Une catégorie `expense` ou `income` place toujours ses lignes de son côté ; un montant de signe contraire la réduit. Un remboursement diminue ainsi la dépense sans créer de revenu.
- Pour une catégorie `both` ou une ligne sans catégorie, le signe décide. L'indicateur `refund` inverse ce choix.
- **Rien n'est converti** : chaque total est donné par devise ([ADR-005](../adr/ADR-005-montants-exacts.md)). Seule exception, à la demande : « Ma situation » sur l'accueil ([ADR-034](../adr/ADR-034-une-seule-monnaie.md)).
