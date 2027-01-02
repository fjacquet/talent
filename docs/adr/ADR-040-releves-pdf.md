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
  écrit en silence. Une ligne d'un autre genre de fichier ne répond qu'à une ligne : les paiements en plus sont
  nouveaux. La règle vaut aussi entre les autres genres de fichiers (camt.053 et camt-csv, Revolut).
- Le compte choisi pour l'autre format de Viseca est proposé quand il n'y en a qu'un. C'est une supposition (la carte
  peut être une autre) : l'aperçu le marque `unsure`, un lot s'y arrête, jusqu'à ce que la personne ait choisi ou que ce
  fichier ait été importé.
- Les limites sont tenues pendant la lecture : 10 Mo, 50 pages, 1 Mio décodé par page, 10 000 lignes de texte, 5 s,
  5 000 lignes du relevé.

## Mémoire mesurée

Mesure du 2 janvier 2027, comme dans l'[ADR-039](ADR-039-classeurs-excel.md) : un programme d'essai décode le corps, lit
le fichier, prépare et décide l'aperçu et l'écrit en JSON, et garde tout. Sans base de données, sans HTTP ; Go 1.27.5,
macOS sur Apple M1 Pro, `GOMEMLIMIT=200MiB`. Mémoire résidente maximale (`/usr/bin/time -l`), trois essais ; le
programme qui ne lit rien prend 20 Mio. Les PDF sont fabriqués et compressés.

| Fichier | Sa taille | Un à la fois | Deux à la fois |
| --- | --- | --- | --- |
| 475 opérations ordinaires, 5 pages | 3 Kio | 26 à 27 Mio | 30 Mio |
| 5 000 opérations écrites en petits blocs, 50 pages | 213 Kio | 64 à 69 Mio | 105 à 110 Mio |
| 5 000 libellés de 2 500 caractères, 50 pages | 113 Kio | 217 à 228 Mio | 286 à 289 Mio |
| 5 000 libellés de 4 000 caractères, 50 pages | 175 Kio | 256 à 262 Mio | 294 à 311 Mio |

**Deux fichiers fabriqués aux limites dépassent les 256 Mio du conteneur** (`mem_limit`), un peu plus que pour un
camt.053 ou un classeur aux limites. Des relevés ordinaires y tiennent très largement. Les limites ne sont pas changées
ici ; les pistes sont de baisser la limite par page, de lire un fichier à la fois, ou de relever `mem_limit`.

## Conséquences

- Bien : un PDF s'importe depuis un téléphone, et un doute est montré avec ce qui a été lu.
- Moins bien : une banque inconnue demande une comparaison à la main.
- Moins bien : un fichier hostile peut faire redémarrer le service.

## Alternatives écartées

- Convertir d'abord avec camt-csv : il faut un ordinateur, et la preuve se perd.
- Refuser tout document non prouvé : la personne n'a alors rien à corriger.
