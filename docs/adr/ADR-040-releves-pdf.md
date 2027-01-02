# ADR-040 : les relevés en PDF

## Statut

Acceptée le 2 janvier 2027. Complète l'[ADR-037](ADR-037-lecture-partagee.md).

## Contexte

Certaines banques ne donnent qu'un PDF, souvent reçu sur un téléphone. Un PDF ne dit pas ses colonnes : un montant peut
être mal lu, une ligne manquée, sans que rien ne le montre.

## Décision

- go-bankfiles lit le texte avec go-pdf. Viseca et Reka sont reconnus ; les autres banques sont lues en devinant, et le
  résultat le dit.
- **L'aperçu dit où il en est** : le nombre de lignes lues, chaque total imprimé à côté de celui des lignes, les lignes
  rejetées avec ce qui en a été lu. Les montants ont le sens du document.
- **Un document non prouvé** (aucun total, un écart, une banque inconnue) n'est écrit qu'avec le champ `compared` : le
  serveur le refuse sans lui (`unproven_unconfirmed`), et un lot s'arrête.
- **Le même mois en CSV et en PDF** : Viseca ne donne pas de référence commune. Un paiement probable est demandé, jamais
  écrit en silence. Une ligne d'un autre genre de fichier ne répond qu'à une ligne : un paiement en plus n'est
  nouveau sans question que s'il a les mêmes jours, le même texte et le même bénéficiaire qu'un paiement demandé ; toute autre ligne proche est
  demandée aussi. La règle vaut aussi entre les autres genres de fichiers (camt.053 et camt-csv, Revolut).
- D'une banque inconnue, seule la première ligne d'un paiement l'identifie : un paiement du premier ou du dernier jour
  tenu pour déjà là est signalé (`edge_day`), comme dans un CSV.
- Le compte choisi pour l'autre format de Viseca est proposé quand il n'y en a qu'un. C'est une supposition (la carte
  peut être une autre) : l'aperçu le marque `unsure`, un lot s'y arrête, jusqu'à ce que la personne ait choisi ou que ce
  fichier ait été importé.
- Les limites sont tenues pendant la lecture : 10 Mo, 50 pages, 1 Mio décodé par page, 1 Mio de texte en tout, 10 000 lignes de texte, 5 s,
  5 000 lignes du relevé.

## Mémoire mesurée

Mesure du 2 janvier 2027, comme dans l'[ADR-039](ADR-039-classeurs-excel.md) : un programme d'essai décode le corps, lit
le fichier, prépare et décide l'aperçu et l'écrit en JSON, et garde tout. Sans base de données, sans HTTP ; Go 1.27.5,
macOS sur Apple M1 Pro, `GOMEMLIMIT=200MiB`. Mémoire résidente maximale (`/usr/bin/time -l`), trois essais ; le
programme qui ne lit rien prend 20 Mio. Les PDF sont fabriqués et compressés.

| Fichier | Sa taille | Un à la fois | Deux à la fois |
| --- | --- | --- | --- |
| 475 opérations ordinaires, 5 pages | 3 Kio | 26 Mio | 30 à 31 Mio |
| des lettres écrites une à une (aucune opération lue) | 600 Kio | 44 à 47 Mio | 66 à 77 Mio |
| 5 000 opérations écrites en petits blocs | 220 Kio | 68 à 70 Mio | 101 à 107 Mio |
| 5 000 libellés, juste sous 1 Mio de texte | 33 Kio | 69 à 70 Mio | 102 à 123 Mio |
| 500 libellés de 2 000 caractères, juste sous 1 Mio | 27 Kio | 44 à 47 Mio | 62 à 70 Mio |
| refusé : plus de 1 Mio de texte | 116 Kio | 60 à 62 Mio | 59 à 61 Mio |
| 50 pages de 1 Mio : tableaux imbriqués, vides, nombres | 120 à 185 Kio | 59 à 70 Mio | 83 à 117 Mio |
| 50 pages de 1 Mio : dictionnaires, tracés, tableau sans fin | 120 Kio | 28 à 32 Mio | 29 à 39 Mio |
| 50 flux de 2 900 objets | 1,4 Mio | 61 à 69 Mio | 100 à 138 Mio |
| refusé : des centaines de milliers d'objets | 8 à 9 Mio | 88 à 126 Mio | 94 à 132 Mio |

**Aucun de ces fichiers ne dépasse les 256 Mio du conteneur** (`mem_limit`), même à deux. La première mesure les
dépassait (jusqu'à 311 Mio) avec de longs libellés : go-bankfiles borne depuis à 1 Mio tout le texte d'un PDF. Ces
fichiers sont ceux que nous avons su fabriquer, pas la preuve qu'il n'en existe aucun de pire.

## Conséquences

- Revenir en arrière : un aperçu de PDF en attente ne doit pas être validé par une version d'avant celle-ci, qui
  ignore `unproven`. Terminez-le ou abandonnez-le d'abord.
- Bien : un PDF s'importe depuis un téléphone, et un doute est montré avec ce qui a été lu.
- Moins bien : une banque inconnue demande une comparaison à la main.
- Moins bien : un relevé de plus de 1 Mio de texte est refusé ; les vrais en sont loin.

## Alternatives écartées

- Convertir d'abord avec camt-csv : il faut un ordinateur, et la preuve se perd.
- Refuser tout document non prouvé : la personne n'a alors rien à corriger.
