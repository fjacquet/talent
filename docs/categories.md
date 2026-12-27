# Catégories et noms connus

## Les catégories

Une nouvelle famille reçoit une liste de départ, celle de
[camt-csv](https://fjacquet.github.io/camt-csv/). Ensuite, elle est à vous : renommez, ajoutez ou
supprimez dans **Réglages > Catégories**. Tous les membres voient les mêmes catégories.

Les catégories de départ s'affichent dans la langue de l'application de chacun, français ou anglais.
Dès que vous en renommez une, votre nom est le même pour tous et n'est jamais traduit, sauf s'il
figure dans la liste de départ : toute catégorie qui porte l'un de ces noms, même créée à la main,
s'affiche traduite.

## Fusionner deux catégories

Ouvrez une catégorie, puis **Fusionner avec…**. Tout ce qu'elle contient passe dans l'autre : les
opérations, les noms connus et les sous-catégories. Une dépense ne se fusionne pas dans un revenu.
L'aperçu compte les opérations que vous voyez, « et peut-être d'autres, non visibles ». **Défaire**
remet ce qui est encore là où la fusion l'a mis ; ce qui a changé depuis reste comme maintenant.

## Les tiers

**Réglages > Tiers** les liste : recherche, nombre d'opérations, catégorie habituelle, nom, logo. Les
noms semblables sont rapprochés en tête de liste.

**Fusionner avec…** fait passer les opérations d'un tiers dans un autre, qui garde son logo, sinon
prend celui du premier. L'ancien nom reste reconnu : un prochain import le range dans le bon tiers. Si
un tiers à vous seul rejoint un tiers commun, son nom devient commun ; l'écran le dit avant. Un tiers
commun ne rejoint jamais un tiers à vous seul.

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
| `sites.yaml` | Le site de chaque nom (propre à Talent) |

```yaml
# debtors.yaml
Boulangerie du Pont: Alimentation
```

- Un nouvel import ajoute et met à jour. Il ne supprime rien.
- Les catégories manquantes de `categories.yaml` sont créées.
- Un nom dont la catégorie n'existe pas est laissé de côté et affiché.
- Deux écritures du même nom, avec et sans accent par exemple, n'en font qu'une.

Après l'import, c'est Talent qui fait référence : les fichiers ne sont jamais relus tout seuls. Les
liens **Exporter** redonnent les quatre fichiers à jour.

## Sites et logos

**Réglages > Catégories > Sites et logos** cherche en une fois les logos des commerçants qui n'en ont
pas : ceux de vos opérations et les noms connus. Rien n'est cherché avant que vous appuyiez sur le
bouton.

Aucun nom n'est envoyé à un moteur de recherche ni à un autre service. Le serveur ne visite que des
adresses, trouvées dans cet ordre :

1. une adresse écrite dans le nom (`www.exemple.ch`) ;
2. la liste des marques connues fournie avec Talent ;
3. à défaut, une adresse composée d'un ou deux mots du nom, gardée seulement si la page porte les mêmes
   mots. Elle est marquée **à vérifier** et n'est pas cochée.

Un nom peut être celui d'une personne. Deux règles tiennent à la catégorie, qui les garde même si vous
la renommez :

- Transferts, virements, famille, enfants, salaire, revenus professionnels et locatifs, pension, prêts,
  allocations, cadeaux, dons et épargne : un nom qui s'y trouve n'est jamais transformé en adresse, pas
  plus qu'un virement entre comptes.
- L'adresse composée (point 3) n'est essayée que là où l'on paie d'ordinaire un commerce : courses,
  alimentation, restaurants, shopping, voiture, transports, abonnements, loisirs, divertissement,
  activités, sport, vacances, voyages, séjours, mobilier, équipement de la maison, animaux et utilités.
  Jamais pour la santé, le bien-être, les soins, les services, la formation, sans catégorie, ni dans une
  catégorie que vous avez créée.

Même là, un nom de deux ou trois mots avec des majuscules, sans chiffre ni mot de métier
(« boulangerie », « SA »…), est pris pour un nom de personne : pas d'adresse composée.

La visite d'une adresse composée fait savoir à votre résolveur DNS, et à qui tient ce domaine, que le
serveur l'a demandée.

Vous cochez, corrigez une adresse, ou choisissez **Ne plus proposer**, puis **Appliquer la sélection**.
Le choix vaut pour toute la famille quand le nom est connu ou le commerçant commun ; pour un commerçant
de vos seuls comptes privés, il ne vaut que pour lui et n'est écrit nulle part où les autres lisent.
Un commerçant créé ensuite sous un nom qui a son logo le reçoit sans rien demander. C'est aussi vrai d'un
import de relevé, dont l'aperçu montre les logos des commerçants déjà connus.

Une recherche par heure et par famille, 300 sites au plus, quatre à la fois ; seule la personne qui l'a
lancée voit ses propositions. Un redémarrage du serveur fait perdre la recherche en cours, rien d'autre.
