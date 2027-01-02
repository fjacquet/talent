# ADR-039 : les classeurs Excel de deux banques

## Statut

Acceptée le 2 janvier 2027. Complète l'[ADR-037](ADR-037-lecture-partagee.md).

## Contexte

Crédit Agricole et Lendosphere donnent des fichiers XLSX, qu'il faut pouvoir importer depuis un téléphone. Un classeur
est un zip de fichiers XML : un petit fichier peut gonfler jusqu'à remplir la mémoire du serveur.

## Décision

- go-bankfiles lit ces classeurs avec la seule bibliothèque standard de Go.
- **Le format vient de la lecture.** Les premiers octets disent seulement « xlsx » ; ce qui est enregistré, montré et
  utilisé pour retrouver le dernier compte choisi est la banque que la lecture reconnaît (`credit-agricole`,
  `lendosphere`). Un autre classeur ou un autre zip est `import_format`.
- **Les limites sont tenues pendant la lecture** : 10 Mo de fichier, 50 Mo décompressés (feuille et textes partagés),
  5 000 lignes, 256 colonnes, 128 Kio par case, 1 Mio de texte par ligne et 10 Mio en tout.
- Chaque compte de Crédit Agricole est un compte, reconnu à son numéro. De Lendosphere, seuls les versements et les
  intérêts sont des lignes.

## Mémoire mesurée

Deux fichiers sont lus à la fois au plus. Mesure du 2 janvier 2027 : un programme d'essai décode le corps, lit le
fichier, prépare et décide l'aperçu et l'écrit en JSON, deux fois en même temps, et garde tout jusqu'à la fin. Sans base
de données, sans HTTP ; Go 1.27.5, macOS sur Apple M1 Pro, `GOMEMLIMIT=200MiB`. Mémoire résidente maximale du
processus (`/usr/bin/time -l`), trois essais ; le programme qui ne lit rien prend 20 Mio.

| Fichier | Sa taille | Un à la fois | Deux à la fois |
| --- | --- | --- | --- |
| 5 000 opérations ordinaires | 60 Kio | 60 à 67 Mio | 103 à 105 Mio |
| 5 000 libellés de 2 000 caractères (10 Mio de texte) | 150 Kio | 164 à 191 Mio | 251 à 256 Mio |
| les mêmes, et 38 Mio de textes partagés | 9,3 Mio | 223 à 230 Mio | 264 à 282 Mio |
| les mêmes, et 1 270 000 textes partagés | 9,2 Mio | 242 à 249 Mio | 293 à 305 Mio |
| pour comparaison, un camt.053 à la limite | 9,0 Mio | 219 à 229 Mio | 256 à 275 Mio |

Le conteneur est limité à 256 Mio (`mem_limit`). Des fichiers ordinaires y tiennent largement. **Deux fichiers fabriqués
aux limites, lus en même temps, peuvent la dépasser** et faire redémarrer le service. Ce n'est pas propre à Excel : un
camt.053 aux limites prend autant. Seule une personne connectée peut envoyer un fichier. Ces limites ne sont pas changées
ici ; les pistes sont de lire un fichier à la fois, ou de relever `mem_limit`.

## Conséquences

- Bien : aucune dépendance de plus, et un fichier ordinaire prend peu de mémoire.
- Moins bien : les comptes Lendosphere n'ont pas de solde auquel comparer celui de Talent.
- Moins bien : un fichier n'est refusé comme inconnu qu'après avoir été lu.

## Alternatives écartées

- Une bibliothèque XLSX générale : bien plus que les cases, et des limites à vérifier à chaque mise à jour.
- Demander un CSV à la personne : ces deux banques ne le donnent pas sous cette forme.
