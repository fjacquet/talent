# Catégories et noms connus

## Les catégories

Une nouvelle famille reçoit une liste de départ, celle de
[camt-csv](https://fjacquet.github.io/camt-csv/). Ensuite, elle est à vous : renommez, ajoutez ou
supprimez dans **Réglages > Catégories**. Tous les membres voient les mêmes catégories.

Les catégories de départ s'affichent dans la langue de l'application de chacun : français, anglais, allemand
ou italien.
Dès que vous en renommez une, votre nom est le même pour tous et n'est jamais traduit, sauf s'il
figure dans la liste de départ : toute catégorie qui porte l'un de ces noms, même créée à la main,
s'affiche traduite.

Une catégorie peut aussi dire où ses lignes vont dans le [dossier impôts](impots.md).

**Dépense fixe** marque ce qui se change difficilement d'un mois à l'autre. Au départ : Logement, Abonnements, Assurances,
Assurance Maladie, Frais Bancaires, Hypothèques, Impôts, Taxes et Utilités. Une sous-catégorie suit sa catégorie tant que
vous n'avez rien choisi pour elle. Cette marque sert à la [part déjà engagée](budgets.md#deja-engage) du budget, à
[Si la paie s'arrête](rapports.md#si-la-paie-sarrete) et à [Ce qui monte](rapports.md#ce-qui-monte).

## Fusionner deux catégories

Ouvrez une catégorie, puis **Fusionner avec…**. Tout ce qu'elle contient passe dans l'autre : les
opérations, les noms connus, les alias et les sous-catégories. Une dépense ne se fusionne pas dans un revenu.
L'aperçu compte les opérations que vous voyez, « et peut-être d'autres, non visibles ». Pour chaque budget
que vous voyez et qui a une ligne sur les deux catégories, il dit si leurs montants sont additionnés (même
période) ou si la ligne de la catégorie qui reste est seule gardée. **Défaire**
remet ce qui est encore là où la fusion l'a mis ; ce qui a changé depuis reste comme maintenant. Seule la catégorie
proposée d'un [alias](#les-alias) ne revient pas : remettez-la dans l'alias.

## Les tiers

**Réglages > Tiers** les liste : recherche, nombre d'opérations, catégorie habituelle, nom, logo. Les
noms semblables sont rapprochés en tête de liste. Un tiers que plus rien n'utilise, par exemple après la suppression de sa
seule opération, n'y est plus montré ; il revient avec son logo dès que son nom ressert.

**Fusionner avec…** fait passer les opérations d'un tiers dans un autre, qui garde son logo, sinon
prend celui du premier. L'ancien nom reste reconnu : un prochain import le range dans le bon tiers. Si
un tiers à vous seul rejoint un tiers commun, son nom devient commun ; l'écran le dit avant. Un tiers
commun ne rejoint jamais un tiers à vous seul.

## Les alias

Un **alias** réunit sous un nom les tiers d'une même enseigne, sans toucher à leur nom : « Coop » prend « Coop-2231
Montreux », « Coop Pronto Sion » et toute succursale à venir.

- **Le créer** : dans **Réglages > Tiers**, ouvrez les alias proposés, ou le menu de la page, **Nouvel alias**. Donnez un
  nom et un ou plusieurs débuts, séparés par une virgule : `mcdonald's, mcdonalds`. L'écran montre les tiers pris avant
  d'enregistrer. Talent n'en propose un que s'il prend au moins trois de vos tiers.
- **Les mots sont entiers** : « Coop » ne prend pas « Coopérative ». Si deux alias conviennent, le début le plus long
  gagne : avec un alias « Coop Vitality », ces pharmacies quittent « Coop ».
- **Dans les rapports par tiers**, une ligne donne le total de l'alias ; ouvrez-la pour voir chaque tiers. Un tiers seul
  dans la période garde son nom. Touchez le total pour voir les opérations.
- **La catégorie proposée** vaut pour tous ses tiers. Un nom connu identique passe avant, pour les exceptions.
- **Le supprimer** ne change rien aux tiers ni aux opérations.
- **Ne plus les voir** : décochez **Grouper les tiers par alias** dans **Réglages**, sous la police. Ce choix vaut pour
  l'appareil ; les alias restent, la catégorie qu'ils proposent et les cinq premiers tiers de l'année aussi.

Un alias est commun à la famille : son nom, ses débuts et sa catégorie sont lus par tous. Chacun n'y voit que ses propres
tiers et les tiers communs ; le total peut donc différer d'une personne à l'autre. **Ne plus proposer** ne vaut que pour vous.

Pour deux noms d'un même magasin, préférez **Fusionner avec…** : un alias groupe, une fusion remplace.

À l'import, le nom d'un tiers garde le numéro court et le lieu du magasin. Les tiers importés avant restent comme ils sont.

## Les noms connus

Un nom connu relie un texte à une catégorie : « Boulangerie du Pont » à Alimentation. Dans
**Réglages > Catégories > Noms connus** (ou **Banque > Noms connus**), vous pouvez chercher, ajouter, corriger et supprimer.

Pour proposer une catégorie, Talent regarde dans cet ordre :

1. la catégorie de la dernière opération que vous voyez chez ce tiers, si elle n'en avait qu'une ;
2. un nom connu identique, sans tenir compte des majuscules, des accents ni de la ponctuation ;
3. la catégorie de l'[alias](#les-alias) qui prend ce nom ;
4. un nom connu qui se lit pareil sans le numéro du magasin, la ville ni l'intermédiaire de paiement :
   « Coop Pronto 1234, Sion CH » vaut « Coop Pronto », et « PayPal *Dropbox » vaut « Dropbox ». C'est une
   comparaison : le texte de la banque reste entier sur l'opération, et la recherche le lit ;
5. une famille de noms : si au moins trois noms connus commencent pareil et que neuf sur dix ont la même
   catégorie, une succursale jamais vue la reçoit aussi. Pour une exception, ajoutez son nom : il passe avant ;
6. un mot-clé présent en entier : « bar » ne trouve pas « barbier ». Si plusieurs mots conviennent, le
   premier de la liste gagne. La ville à la fin du texte ne compte pas ;
7. la dernière catégorie de l'enseigne : celle de « Coop » pour « Coop-2231 Montreux ».

À l'import d'un CSV qui a une colonne de catégorie, une catégorie du même nom passe avant tout. Une exception : dans un
CSV de camt-csv, elle passe après les étapes 1 et 2, pour que vos corrections tiennent.

Des noms ajoutés après un import ne changent pas ce qui est déjà là. Pour les appliquer : **Au quotidien > Opérations**,
**Sélectionner**, cochez, puis **Catégorie** et **Selon les noms connus**. Talent dit d'abord ce qui changerait. Les opérations sans
catégorie sont classées ; celles classées autrement ne changent que si vous cochez la case. Un seul **Défaire** les reprend toutes.

### Ce que Talent apprend

Quand vous choisissez une catégorie, sur une opération, sur plusieurs ou dans l'aperçu d'un import, le nom du tiers entre dans la
liste. **Toute la famille en profite, et peut donc lire ce nom**, même s'il vient d'un compte privé. Le montant, la date, le compte et
votre nom n'y entrent jamais. Talent n'apprend rien de ce qu'il propose seul, ni d'un virement, d'un remboursement ou d'une opération à
plusieurs lignes.

Si le nom est déjà connu sous une autre catégorie, la liste ne change pas : l'écart entre le nom et la dernière opération vous attend
sous **À trancher**, en haut de **Noms connus**, même si c'est une règle ou un import qui l'a classée. La page [À faire](utiliser.md#ce-quil-reste-a-faire) le rappelle.

- **Changer pour tous** : le nom prend la nouvelle catégorie. La case reclasse aussi les opérations passées restées à l'ancienne, parmi
  celles que vous pouvez modifier. **Défaire** reprend les opérations, pas le nom. Il est refusé si un relevé validé en tient une.
- **Une seule fois** : rien ne change, et la question n'est plus posée à personne.
- **Remettre en** (la catégorie connue) : le nom ne change pas. Ses opérations classées comme la dernière reviennent à la catégorie
  connue, parmi celles que vous pouvez modifier. Celles d'une troisième catégorie ne bougent pas. **Défaire** marche de même.

**Tout ajouter** reprend d'un coup les noms classés dans vos opérations et absents de la liste, y compris par une règle ou un import.

### Changer plusieurs noms

Cherchez, cochez des noms ou **Tout cocher** (tout ce que la recherche trouve), puis choisissez **Catégorie** ou **Supprimer**. Une
action porte sur 1 000 noms au plus. La case, cochée d'avance, reclasse aussi les opérations passées restées à l'ancienne catégorie. Sans
elle, l'import suivant suit encore la dernière opération, et le nom revient sous **À trancher**.

Un nom supprimé revient si vous classez de nouveau ce tiers, ou avec **Tout ajouter**. La liste n'a pas de **Défaire** : [exportez-la](#importer-et-exporter) avant un grand changement.

## Les règles

Pour classer toujours de la même façon un libellé, ouvrez une de ses opérations et choisissez
**Toujours faire ainsi pour ce libellé**. La règle dit :

- **quand** : le tiers ou le texte de la banque **contient** un mot (majuscules et accents ne comptent
  pas), pour une dépense ou une recette, et si vous le voulez à partir d'un montant, jusqu'à un montant
  ou sur un seul compte ;
- **alors** : un tiers, une catégorie, hors rapports et budgets. Jamais un montant, une devise, un compte
  ni une date.

Un enregistrement change 1 000 opérations au plus. Avant d'enregistrer, Talent montre les opérations existantes qui changeraient, avant et après. Vous
pouvez les changer, ou garder la règle pour la suite seulement. Le changement se défait d'un coup avec
**Défaire**. Les opérations verrouillées par un relevé, les virements et les opérations à plusieurs
lignes restent telles quelles ; quand vous modifiez une règle, celles que quelqu'un a classées à la main
depuis sa création aussi, y compris ce qui a été répondu dans l'aperçu d'un import. Une catégorie
supprimée sans remplacement emporte les règles qui ne disaient qu'elle ; celles qui posent aussi un tiers
ou « hors rapports » restent.

Les échéances à venir qu'une série a écrites ne sont pas touchées : elles suivent leur série. Il en est de
même de l'argent venu d'un fichier de titres ou de crypto (frais, taxes), classé avec ses mouvements.

Renommer un tiers par une règle ne change pas celui des séries : la prévision reconnaît un paiement saisi
à la main au tiers de la série, et compterait deux fois un loyer renommé. Pour renommer un tiers partout,
[fusionnez-le](#les-tiers).

Une règle passe avant la dernière catégorie du tiers et les noms connus. Si plusieurs conviennent, la
plus précise gagne (le plus de conditions), puis la plus récente. À l'import, la ligne dit quelle règle
l'a classée ; ce que vous y choisissez vous-même l'emporte. **Vos règles ne sont visibles que de vous**
et n'agissent que sur ce que vous pouvez modifier. Elles sont listées, modifiables et supprimables dans
**Réglages > Catégories > Noms connus**.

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
Un commerçant créé ensuite sous un nom qui a son logo, ou dans une enseigne qui a le sien, le reçoit sans rien demander. C'est aussi vrai d'un
import de relevé, dont l'aperçu montre les logos des commerçants déjà connus.

Vous pouvez relancer la recherche quand vous voulez. Quatre sites sont visités à la fois ; seule la
personne qui l'a lancée voit ses propositions. Un redémarrage du serveur fait perdre la recherche en cours, rien d'autre.
