# Rapports

Les rapports sont sur plusieurs écrans :

| Écran | Où |
| --- | --- |
| **Dépenses et revenus** | espace **Bilans** ; sur un ordinateur, aussi par les chiffres du mois de l'accueil |
| **Patrimoine net** | espace **Bilans** ; aussi par **Ma situation** sur l'accueil |
| **Bilan annuel** et [Dossier impôts](impots.md) | espace **Bilans** |
| **Prévision** | espace **Budget** ; **Simuler** avec le menu simple du téléphone |

Voir [Se repérer](utiliser.md#se-reperer). Ils demandent le réseau.

## Dépenses et revenus

![Les dépenses d'un mois par catégorie, et le diagramme d'où vient l'argent et où il va](images/rapports.webp)

Choisissez une période (mois, trimestre, année, ou deux dates libres), puis les dépenses ou les
revenus. **Affiner** change le groupement (par **catégorie**, par **tiers** ou par **compte**), la comparaison,
les comptes et le type de graphique ; fermé, il dit ce qui est changé. Chaque devise a son propre bloc :
rien n'est converti ni additionné d'une devise à l'autre.

- Une catégorie comprend ses sous-catégories. Les lignes classées directement dans la catégorie
  apparaissent sous « Sans sous-catégorie ».
- Un remboursement diminue la dépense ; il ne compte pas comme un revenu.
- Les virements entre comptes ne sont pas comptés, mais leurs frais le sont.
- Les ajustements de solde et les opérations prévues ou annulées ne sont pas comptés, ni les lignes
  mises [hors des rapports et des budgets](budgets.md#une-operation-a-part).

Toucher une ligne ouvre la liste des opérations qui la composent. Le total de la liste est celui de
la ligne.

**Choisir les comptes** : sous **Affiner**, **Comptes du rapport** liste ceux que vous lisez ; cochez ceux du
rapport. Aucun coché vaut tous.

Sous le total, le **taux d'épargne** : (reçu − dépensé) / reçu, par devise, sur la période affichée. Il
reprend les sommes des rapports, sans virements, ajustements ni lignes exclues : épargner, verser au 3a ou
rembourser le capital d'un prêt n'est donc pas une dépense. Sans rien de reçu, pas de taux ; quand la
dépense dépasse, la page dit de combien.

## Ce qui monte

Sous les dépenses par catégorie, au plus trois catégories qui coûtent nettement plus : la moyenne des trois derniers mois
entiers dépasse celle des mois d'avant d'un dixième au moins, et de 20 par mois au moins. Seulement ce qui peut s'ajuster :
ni les dépenses fixes, ni les [projets](projets.md). Il faut six mois entiers ; rien ne monte, rien ne s'affiche. Ce bloc
regarde vos comptes de tous les jours, quels que soient la période et les comptes du rapport.

## Cumul d'une catégorie

Ouverte depuis un rapport par catégorie, ou depuis le Sankey, la liste commence par une
[courbe](utiliser.md#lire-une-courbe) : le **dépensé** (ou le **reçu**) additionné depuis le début de la
période. En pointillé, la période d'avant ; au-dessus, l'écart avec elle au même jour (rien si elle n'a
aucune opération). **Par mois**,
proposé dès deux mois, montre une barre par mois. Sans les filtres de dates, vous choisissez 1 mois, 1 an
ou Tout ; Tout n'a pas de période d'avant. Un autre filtre (compte, tiers, recherche) retire la courbe.

## D'où vient l'argent, où il va

Groupé par **catégorie** et sans comparaison, le rapport commence par un **Sankey** pour chaque devise :
à gauche les catégories de revenus, à droite celles de dépenses, pour la période et les comptes choisis,
quel que soit le choix entre dépenses et revenus. La largeur d'une bande au centre est proportionnelle à
son montant ; la plus petite garde une taille qu'un doigt trouve.

- **Reste** : ce qui a été reçu et pas dépensé. **Pris sur les réserves** : ce qui a été dépensé en plus.
  Les virements n'y sont pas : l'argent mis de côté est dans « Reste ».
- Une catégorie dont les remboursements dépassent les dépenses passe de l'autre côté, marquée
  **Remboursé**.
- Sept bandes au plus par côté avant de déplier, les plus petites réunies dans **Autres**.
- Touchez une bande (ou Tab puis Entrée) pour lire son montant, sa part (de l'argent entré, ou de l'argent
  sorti quand il a fallu prendre sur les réserves) et ouvrir ses opérations. Un
  second toucher la déplie en sous-catégories ; **Tout replier** revient.

La liste des chiffres reste sous le dessin. **Barres**, sous **Affiner**, ne garde que la liste ; le choix est
retenu sur l'appareil. Le Sankey ne s'imprime pas.

## Comparer deux périodes

**Comparer avec**, sous **Affiner**, met à côté de la période choisie **la période précédente**, de même durée, ou la
même **un an avant**. Chaque catégorie, tiers ou compte montre les deux montants et l'écart, devise
par devise ; un tiret marque ce qui n'existe que d'un côté. Chacun des deux montants ouvre ses
opérations.

Une période en cours s'arrête à aujourd'hui, et l'autre après le même nombre de jours (ou à sa fin,
si elle est plus courte). La page écrit les dates comparées.

## Enregistrer un rapport

**Enregistrer le rapport** garde sous un nom la période, les dépenses ou revenus, le groupement, les
comptes et la comparaison. Le mois, le trimestre ou l'année en cours, ou le précédent, restent
relatifs : « le mois dernier » montre toujours le mois dernier. Une période plus ancienne ou libre
garde ses dates.

**Enregistrer le rapport** et **Imprimer** sont en haut à droite (sous **⋯** sur un téléphone). Les rapports
enregistrés apparaissent sous **Affiner**, avant les chiffres : touchez le nom pour l'ouvrir, le crayon
pour le renommer, la corbeille pour le supprimer. Vous seul les voyez.

## Imprimer

**Imprimer** ouvre l'impression du navigateur, qui sait aussi en faire un PDF : une page A4 en noir
et blanc, avec la période et la date d'impression.

## Patrimoine net

![Le patrimoine net, une courbe par devise](images/patrimoine.webp)

Une [courbe](utiliser.md#lire-une-courbe) par devise donne le solde de vos comptes, valeur des titres
comprise : un point par jour sur **1 mois** et sur **1 an** ; **Tout** part du premier compte, avec un point
par jour, semaine, mois ou trimestre, le plus fin qui tient en 400 points. Le dernier point est aujourd'hui.

La courbe a deux couches : **les comptes** en bas, **les titres** au-dessus. Le sommet est le patrimoine.
L'échelle part de zéro, une légende nomme les couches et les deux parts sont dites pour le jour choisi. La
courbe reste **d'une seule ligne** quand la devise n'a pas de titres sur la période, ou quand les comptes
passent sous zéro un jour (un prêt, par exemple) : deux couches ne sauraient pas le montrer. Un titre sans
cours est nommé, jamais compté zéro.

[Une devise où rien n'est détenu n'a pas de courbe](utiliser.md#laccueil).

- Les comptes que vous avez retirés du total n'y sont pas.
- Un compte clôturé compte tant qu'il était ouvert.
- D'un compte dont vous ne voyez que le solde, il n'y a pas d'histoire : la page dit combien de
  comptes manquent pour cette raison.

## Bilan annuel

![Le bilan annuel : reçu et dépensé, patrimoine au début et à la fin, premiers tiers](images/bilan.webp)

**Bilans > Bilan annuel** : une page par année, à lire ou à imprimer. Reçu, dépensé et taux
d'épargne ; patrimoine au début et à la fin de l'année, prévoyance à part ; les cinq premiers tiers en
dépenses ; les catégories face à l'année d'avant. Ce sont les chiffres des rapports : ils ne diffèrent
pas d'une page à l'autre.

L'année en cours est **provisoire**. Si l'année d'avant n'est pas complète dans Talent (aucun compte
ouvert à son 1er janvier), il n'y a pas de comparaison, et la page le dit. Un compte ajouté en cours
d'année est nommé, car il augmente le patrimoine sans que rien n'ait été gagné. Pas de CSV.

## Prévision

L'écran **Prévision** donne d'abord le [reste à vivre](utiliser.md#le-reste-a-vivre), puis ce que devrait devenir un solde dans 3, 6 ou 12 mois, pour
chaque compte que vous lisez et pour tous ceux d'une devise comptés dans le total (« Comptes du total »). C'est l'argent
des comptes, sans la valeur des titres. On choisit la durée et, sous **Compte**, la ligne affichée.

Seul **Aujourd'hui** est un chiffre réel. Tout ce qui est marqué **Prévu**, en italique, et la courbe
en tirets sont une estimation. Aujourd'hui et ce qui est à venir restent au centime ; ce qui dépend des
habitudes est arrondi et précédé d'« environ » : à la dizaine, à la centaine dès 10 000. Chaque
montant est arrondi pour lui-même : leur somme peut différer du total affiché. Un montant que l'arrondi
réduirait à zéro reste au centime, et un point le plus bas sous le minimum est arrondi vers le bas. Elle se compose
de deux parts, montrées à part :

- **Les opérations et séries à venir** : les opérations prévues et les jours suivants de vos
  [échéances](echeances.md). Une opération en retard est attendue demain.
- **Les habitudes** : la moyenne par jour des dépenses et des revenus des six derniers mois entiers
  (le mois en cours n'y est pas).

Les habitudes ne comptent que les lignes classées des opérations comptabilisées. N'y sont pas : les
virements, les ajustements, les opérations sur titres, les lignes mises hors des rapports, ce qu'une
échéance a écrit, et ce qui ressemble à une échéance en cours (même tiers, ou sans tiers mêmes
catégories, et montant à 10 % près ou dans sa tolérance), pour ne pas compter deux fois un loyer. Devant
une échéance qui n'a pas encore commencé, les paiements faits à la main restent une habitude jusqu'à la
veille de sa première occurrence.

Une échéance **à l'arrêt** n'ajoute aucun jour à venir ; la page dit combien il y en a.

**Les montants exceptionnels** sont laissés de côté : une opération plus grosse qu'un mois ordinaire
de toutes les autres (dépenses et revenus à part), sauf s'il y en a au moins trois d'au moins la
moitié de sa taille en six mois. Une voiture achetée une fois ne devient pas une habitude ; un loyer
payé chaque mois en reste une. Une opération écartée ne compte plus dans le jugement de la suivante.
La page donne le total écarté et mène à chacune de ces opérations.

Ces règles ont leurs limites : trois grosses dépenses différentes, la plus petite d'au moins la moitié de
la plus grande, passent pour des habitudes ; un montant annuel plus petit qu'un mois ordinaire, une
assurance par exemple, compte dans la moyenne.

**Exemple.** De juillet à décembre (184 jours), 300 CHF de courses par mois et une voiture à
8000 CHF : la voiture est écartée, les habitudes sont 1800 ÷ 184 = 9,78 CHF par jour, soit 880,43 CHF
de dépenses sur 90 jours, dit « environ 880 CHF ».

Il faut **trois mois entiers** d'opérations sur un compte : le mois de sa première opération ne compte
que si elle est du 1er. Sinon, la prévision ne contient que ce qui est à venir, et la page le dit.

La page donne aussi le **point le plus bas** avec son jour et, pour un compte qui a un
[solde minimal](echeances.md), le premier jour où il passerait dessous : « vers le » quand ce sont les
habitudes qui le décident. D'un compte dont vous ne voyez que le solde, il n'y a pas de prévision.

Sous la [courbe](utiliser.md#lire-une-courbe) viennent les opérations prévues du jour choisi ou de la
période. Les habitudes, et les échéances à plus de 45 jours, ne sont pas encore des
opérations : elles comptent dans la courbe sans y être listées. Rien n'est enregistré : tout est calculé à l'ouverture.

### Et si

Au-dessus de la courbe, **Et si…**, ouvert au départ, ajoute des montants imaginaires à la ligne affichée (un compte ou une
devise) : en plus ou en moins, une fois ou chaque mois, à partir d'une date à venir, cinq au plus. La
courbe prévue reste, celle de l'hypothèse s'ajoute en traits et points ; au-dessus du formulaire viennent son
point le plus bas, « au lieu de » celui de la prévision, et le jour où le solde minimal serait franchi. Tout est
calculé dans votre navigateur : rien n'est envoyé ni gardé, et quitter la page efface l'hypothèse.

### Si la paie s'arrête

En bas de **Prévision**, combien de mois entiers votre argent dure sans aucun revenu.

- **L'argent disponible** : les comptes courants, d'épargne et d'espèces du total, moins ce que doivent les cartes. Ni le
  2e pilier, ni le 3a, ni les titres, ni les biens.
- **Ce qui part chaque mois** : la moyenne des douze derniers mois entiers au plus, trois au moins, et les remboursements
  d'emprunts. Les [projets](projets.md) n'y sont pas.
- **Le curseur** dit ce que vous garderiez des dépenses à ajuster, courses comprises : 100 %, la vie d'aujourd'hui ; 0 %,
  les seules [dépenses fixes](categories.md#les-categories).

Avec moins de douze mois, des factures annuelles peuvent manquer : la page le dit. Un compte dont vous ne voyez que le
solde n'est pas compté.
