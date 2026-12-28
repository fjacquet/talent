# ADR-022 : la prévoyance est une marque sur le compte, hors du total

## Statut

Acceptée.

## Contexte

L'argent du 2e pilier et du 3a appartient à la personne, mais elle ne peut pas en disposer. Compté avec le
reste, il fait croire à une aisance qui n'existe pas. La déclaration d'impôt demande aussi ce qui a été versé
au 3a dans l'année.

## Décision

Un compte épargne, actif ou titres porte une marque facultative : 2e pilier ou 3a. Un compte marqué est hors
du total, sauf pour qui l'y met exprès ; sa somme est donnée à part, par devise.

Le versé au 3a se calcule à la lecture : les virements arrivés sur les comptes 3a dans l'année, moins ceux
qui en repartent vers un compte qui n'est pas un 3a. Il est donné par titulaire. Le plafond des salariés
affiliés à une caisse de pension vient d'un fichier du dépôt, une ligne par année, repris de l'Office fédéral
des assurances sociales.

## Conséquences

- Bien : un 3a en titres reste un compte de titres, avec ses cours et ses positions.
- Bien : marquer un compte après coup le sort du total de tous ceux qui ne l'y avaient pas mis exprès.
- Seuls les titulaires voient les droits d'un compte : à qui n'est pas titulaire, le versé est donné compte
  par compte, sans personne ni plafond.
- Chacun ne compte que ce qu'il lit : un virement venu d'un 3a qu'il ne voit pas est compté comme un
  versement.
- Une nouvelle année demande une ligne dans le fichier ; sans elle, le versé est donné sans plafond.

## Alternatives écartées

- Un type de compte de plus : un 3a en titres ne pourrait plus être un compte de titres.
- Un compte « Actif » avec un objectif : mélangé à l'argent disponible.
