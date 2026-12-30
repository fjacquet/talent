# Budgets et objectifs

On ouvre les budgets par **Budget > Budgets** dans le [menu](utiliser.md#se-reperer) (sur un téléphone, avec le
menu complet), ou depuis l'accueil (**Mon budget**). **Objectifs**, dans le même espace, mène aux objectifs de
la même page. Ils demandent le réseau.

La page donne d'abord la réponse pour le mois affiché, comme l'accueil, puis **À faire ce mois** (ce qui est à
mettre de côté, les factures à payer), les lignes et les objectifs. **Nouveau budget**, **Nouvel objectif** et
**Modifier** sont en haut à droite (sous **⋯** sur un téléphone). Sur un téléphone, les lignes les plus justes
viennent d'abord : celles qui dépassent, puis la plus grande part utilisée, prévu compris.

## Un budget

![Le budget du mois : ce qui est dépensé, ce qui reste, ce qui est engagé et ce qu'il faut mettre de côté](images/budgets.webp)

**Nouveau budget** demande un nom, les comptes comptés (tous d'une même devise) et des lignes. Chaque
ligne porte une catégorie, un montant et une période : semaine, mois, trimestre, semestre ou année.

- Dès trois mois complets de données, **Proposer d'après les mois passés** remplit les lignes avec les
  moyennes des douze derniers mois au plus. À corriger avant de créer. Si vous changez les comptes, les
  lignes proposées que vous n'avez pas retouchées s'effacent ; les vôtres restent.
- Rien n'est converti : en changeant de devise, un montant saisi est vidé, et le champ rappelle ce qu'il
  était (« était 1 500 CHF »).
- Une ligne sur une catégorie comprend ses sous-catégories, sauf celles qui ont leur propre ligne.
- **Autres catégories** prend tout ce que les autres lignes ne prennent pas.
- Chaque dépense compte une fois et une seule. Un remboursement diminue la dépense. Les virements, les
  ajustements et les opérations annulées ne comptent pas. Les opérations prévues ne sont pas du
  dépensé : elles sont montrées à part.
- Ce qui n'entre dans aucune ligne apparaît sous **Hors budget**. C'est compté sur la période des
  lignes au mois, par exemple du 25 au 24, dont les dates sont alors écrites ; sans ligne au mois, sur
  le mois affiché.

Chaque ligne montre le dépensé, le montant, une barre et le repère du temps écoulé. Elle dit aussi ce
qui est **encore prévu** dans la période : les opérations prévues, saisies à la main ou écrites par une
échéance. Une échéance en retard, pas encore confirmée, compte dans la période d'aujourd'hui. Le **reste**
est le même partout : le montant, report compris, moins le dépensé et ce qui est encore prévu (« prévu
compris »).

Toucher une ligne ouvre la liste de ses opérations, les prévues à part sous **Encore prévu** avec leur
total. Au-dessus, la [courbe](utiliser.md#lire-une-courbe) du dépensé (ou du reçu) additionné dans la
période de la ligne, et un trait au montant de la ligne, report compris. L'[accueil](utiliser.md#laccueil)
dit si vous êtes dans le budget et nomme les lignes qui dépassent.

## Sur ordinateur

Le budget est un tableau : les trois périodes précédentes (le dépensé), puis le **dépensé**, le **prévu**,
le **montant** et le **reste** (montant + report − dépensé − prévu). La case du montant est celle que l'on
saisit, avec à côté ce qui est reporté (« +100 reportés »). Le total ne compte que les lignes au
mois ; les autres périodes et les revenus viennent dessous. Toucher un dépensé ou un prévu ouvre ses
opérations.

La personne qui a créé le budget tape le montant directement dans sa case. **Entrée** enregistre et
descend, **Maj + Entrée** monte, les flèches haut et bas changent de ligne, **Tab** continue, **Échap**
abandonne. Le nouveau montant vaut pour cette période et les suivantes, et il est enregistré aussitôt ;
Si un autre montant était prévu pour plus tard, la case le dit avant d'enregistrer (« remplace aussi 750
dès mars »). **Annuler**, dans le message, remet tous les montants comme ils étaient, ceux prévus plus tard
compris. Si le montant a changé entre-temps, rien n'est écrit et la case montre le montant actuel. On ajoute une ligne au mois sous le tableau et on en retire une au bout de sa rangée.

## Déjà engagé

Une barre dit quelle part du budget est prise avant que vous ne choisissiez quoi que ce soit : **Fixe**, **À ajuster**, et
**Reste** quand le budget a une ligne de revenus. Les parts sont celles des revenus prévus, ou sans eux des dépenses
prévues. Chaque ligne compte pour un mois, même à l'année ou au trimestre. **Fixe** se règle dans chaque
[catégorie](categories.md#les-categories) ; **Autres catégories** est à ajuster.

## Changer un budget

**Modifier**, en haut à droite de la page Budgets, est réservé à la personne qui l'a créé.

- Un nouveau montant s'applique à **cette période et aux suivantes** ; on peut aussi choisir cette
  période seulement, ou toutes. Les périodes passées ne bougent pas, sauf avec « toutes ».
- Sous **Plus de détails** : **reporter** le reste et le dépassement d'une période à la suivante (sans
  limite de temps), et les dates de début et de fin.
- Fusionner deux catégories additionne leurs montants si les deux lignes ont la même période ; sinon la
  ligne de la catégorie qui reste est gardée. Supprimer une catégorie sans remplacement retire sa ligne.

## Une opération à part

Sur le détail d'une opération, ou à la saisie, sous **Plus de détails** :

- **Hors des rapports et des budgets** : la ligne reste dans le solde du compte.
- **Période de budget** : la compter dans la période précédente ou la suivante, par exemple un loyer
  payé le 30 pour le mois d'après.

## Partager

Un budget se partage avec des membres de la famille. Chacun ne le voit que **tant qu'il voit les
opérations de tous ses comptes** : sinon ses totaux révéleraient des opérations privées. Qui perd ce
droit perd le budget aussitôt, son auteur compris. L'auteur voit à qui il l'a proposé ; s'il est
titulaire de tous les comptes, l'écran dit aussi qui ne le voit pas.

## Objectifs d'épargne

Un objectif a un nom, un montant, un compte qui l'alimente et, si l'on veut, une date. Seul sur son
compte, ce qui est atteint est le solde du compte, ou le montant **mis de côté pour cet objectif** si
vous en avez saisi un. Avec une date, Talent donne l'effort par mois, arrondi vers le haut, sur
le nombre d'échéances mensuelles qui restent jusqu'à elle (aujourd'hui non compris, une au moins) : du
1er janvier au 28 février, une ; du 1er janvier au 1er mars, deux. L'écran dit sur combien de mois.
Choisir un compte d'une autre devise vide de même le montant à atteindre.
Sans date, le mois d'arrivée au rythme des trois derniers mois. Un objectif n'est visible que de vous.

### Plusieurs objectifs sur un compte

Un même franc ne compte jamais deux fois. Dès qu'un compte porte plusieurs de vos objectifs, chacun
compte le seul montant que vous avez mis de côté pour lui ; sans montant, il est **à répartir**. Rien ne
bouge sur le compte. La page des objectifs dit ce qui reste (« Livret : 10 000, réparti 7 000, reste
3 000 »), et le formulaire propose de prendre ce reste. Si vous avez réparti plus que le solde, elle dit
ce qui manque, et aucun de ces objectifs n'est atteint. L'effort par mois porte sur ce qui manque à la
cible ; l'arrivée estimée n'est donnée qu'à un objectif seul sur son compte. Choisir un autre compte
vide le montant mis de côté.

La limite : les objectifs d'une autre personne sur le même compte ne sont ni comptés ni signalés. Deux
personnes peuvent donc compter le même argent.

La page d'un objectif montre la [courbe](utiliser.md#lire-une-courbe) du solde de ce compte, avec un trait à la cible (seulement si l'objectif
compte tout le solde). Un objectif
alimenté par un compte de titres n'en a pas : la courbe du compte y ajoute la valeur des titres, que
l'objectif ne compte pas.

## Provisions

Une provision est un objectif qui revient : impôts, assurance, vacances. Dans un objectif, remplissez
**Revient tous les (mois)**, de 1 à 120 ; la date devient obligatoire. Elle ne compte que ce que vous
avez mis de côté pour elle (zéro au début), jamais tout le solde du compte. L'effort par mois est ce qui
manque, divisé par les mois qui restent, arrondi vers le haut ; la date passée, tout ce qui manque.

- **Mettre de côté** ajoute l'effort du mois, une fois par mois. Aucun argent ne bouge.
- **Payée**, sur la page de la provision, et sous **À faire ce mois** quand la facture est due, demande le montant réellement payé, rempli d'avance avec le montant visé. Il est retiré de ce
  qui est mis de côté, sans descendre sous zéro, et la date avance d'un pas : un 31 reste un 31 après
  un mois court. Cochez **Viser ce montant la prochaine fois** s'il a changé. Une facture en retard de
  plusieurs périodes se paie une période à la fois.
- **Annuler** remet comme avant le dernier de ces deux gestes, tant que rien d'autre n'a changé la
  provision.

La page Budgets et l'accueil d'un ordinateur disent le total **à mettre de côté ce mois**, par devise. Il compte
les provisions et les objectifs avec une date ; un objectif en retard ou atteint n'y est pas. Un objectif
seul sur son compte, sans montant mis de côté, calcule son effort sur le solde du 1er du mois et en
retire ce que le compte a gagné depuis. Avec un montant mis de côté, l'effort du mois est fait dès que ce
montant a augmenté dans le mois.

Talent
**propose** une provision pour chaque échéance de dépense qui revient tous les 2 mois ou plus et n'en a
pas une du même nom : il reste à l'enregistrer. Comme un objectif, une provision n'est visible que de vous.
