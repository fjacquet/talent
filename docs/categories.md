# Catégories et noms connus

## Les catégories

Une nouvelle famille reçoit une liste de départ, celle de
[camt-csv](https://fjacquet.github.io/camt-csv/). Ensuite, elle est à vous : renommez, ajoutez ou
supprimez dans **Réglages > Catégories**. Tous les membres voient les mêmes catégories, sous les mêmes
noms, quelle que soit la langue de leur application.

## Les noms connus

Un nom connu relie un texte à une catégorie : « Boulangerie du Pont » à Alimentation. Dans
**Réglages > Catégories > Noms connus**, vous pouvez chercher, ajouter, corriger et supprimer.

Pour proposer une catégorie, Talent regarde dans cet ordre :

1. la catégorie de la dernière opération que vous voyez chez ce tiers, si elle n'en avait qu'une ;
2. un nom connu identique, sans tenir compte des majuscules, des accents ni de la ponctuation ;
3. un mot-clé présent en entier : « bar » ne trouve pas « barbier ». Si plusieurs mots conviennent, le
   premier de la liste gagne.

À l'import d'un CSV qui a une colonne de catégorie, une catégorie du même nom passe avant tout.

Vous pouvez toujours choisir une autre catégorie. Ni une saisie ni un import de relevé n'ajoutent rien à
cette liste : toute la famille la voit, et un nom pourrait révéler un compte privé.

## Importer et exporter

Les fichiers sont ceux de camt-csv. À l'import, choisissez-les ensemble ; leur nom doit rester
reconnaissable.

| Fichier | Contenu |
| --- | --- |
| `categories.yaml` | Les catégories et leurs mots-clés |
| `debtors.yaml` | Les noms que vous payez |
| `creditors.yaml` | Les noms qui vous paient |

```yaml
# debtors.yaml
Boulangerie du Pont: Alimentation
```

- Un nouvel import ajoute et met à jour. Il ne supprime rien.
- Les catégories manquantes de `categories.yaml` sont créées.
- Un nom dont la catégorie n'existe pas est laissé de côté et affiché.
- Deux écritures du même nom, avec et sans accent par exemple, n'en font qu'une.

Après l'import, c'est Talent qui fait référence : les fichiers ne sont jamais relus tout seuls. Les
liens **Exporter** redonnent les trois fichiers à jour.
