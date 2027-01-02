# Importer un relevé

**Importer** se trouve dans l'espace **Banque** (**Importer un relevé** sur sa page), en haut à droite des
pages **Opérations** et **Comptes** (sous **⋯** sur un téléphone), et sur l'accueil tant qu'il n'y a aucun
compte. Rien n'est écrit avant que vous n'ayez vu l'aperçu.

La page [À faire](utiliser.md) rappelle d'importer un compte qui bouge presque tous les mois et dont la dernière ligne
de banque, ou le dernier mouvement de titres importé, a plus de 31 jours.

## Les fichiers

Talent lit les relevés camt.053, les exports CSV de Revolut et de Viseca, le
[CSV de camt-csv](#fichiers-de-camt-csv), les
[fichiers de titres et de crypto](#titres-et-crypto), les autres fichiers CSV, les
[fichiers Excel de Crédit Agricole et de Lendosphere](#fichiers-excel-de-credit-agricole-et-de-lendosphere) et les
[relevés en PDF](#releves-en-pdf).
Un fichier fait 10 Mo et 5 000 lignes au plus (10 000 pour l'historique d'une autre application). Plusieurs
fichiers choisis ensemble passent l'un après l'autre, du plus ancien au plus récent. Si vous rechargez la
page, l'aperçu en cours est gardé sur le serveur ; les fichiers suivants sont à choisir à nouveau. Vous
n'avez qu'un aperçu à la fois : un nouveau fichier remplace le précédent. Le fichier lui-même n'est pas
gardé, seulement les lignes lues.

## Fichiers de camt-csv

Le CSV standard de camt-csv (29 colonnes, séparées par des virgules) est reconnu à ses titres : aucune
colonne à indiquer.

Demandez le format standard, car camt-csv écrit celui d'iCompta par défaut :

```bash
camt-csv convert -f standard -i releve.xml -o releve.csv
```

- Vos règles, la catégorie de votre dernière opération chez ce tiers, puis un nom connu identique, passent avant celle du fichier : vos
  corrections tiennent. La catégorie du fichier est ensuite gardée quand une catégorie du même nom existe ; sinon tout se décide
  comme d'habitude. « Uncategorized » et « Non classé » ne sont pas des
  catégories.
- Un fichier qui vient d'un camt.053 garde la référence de la banque : la même opération, importée des
  deux côtés, n'entre qu'une fois. Pour Viseca, Revolut ou un PDF, rien ne permet d'en être sûr : Talent
  demande. Si le fichier ne nomme pas le compte, choisissez le compte existant plutôt que d'en créer un.
- Les lignes de titres et de crypto sont refusées, car ce format n'en dit pas assez : importez le
  [fichier du courtier](#titres-et-crypto).
- Le taux de change, arrondi dans ce format, n'est pas repris.

## Fichiers Excel de Crédit Agricole et de Lendosphere

Le téléchargement `.xlsx` de ces deux établissements est reconnu à son contenu, sans colonne à indiquer. Tout autre
classeur Excel, et tout autre document, est refusé. Seule la première feuille est lue, telle qu'elle est écrite : aucune
formule n'est calculée. Un fichier fait 10 Mo et 5 000 lignes au plus, 256 colonnes, et 50 Mo une fois décompressé.

**Crédit Agricole** met tous vos comptes dans un seul fichier : Talent en propose un par numéro, au nom du titulaire.
Deux comptes du même titulaire sont proposés sous le même nom : changez-en un. Le solde du fichier est celui du jour du
téléchargement, et le solde de départ proposé s'en déduit. Quand la période du fichier se termine avant ce jour, le
solde imprimé n'est pas celui de la période : Talent ne propose pas de solde de départ, saisissez-le. Quand une ligne d'un compte est illisible, elle est montrée
avec son texte, les autres sont écrites, et aucun solde de départ n'est déduit : saisissez-le.

Le fichier nomme un compte par son numéro de 11 chiffres : un compte créé à la main avec son IBAN complet n'est pas
reconnu. La première fois, touchez **Ce compte existe déjà : le choisir** au lieu d'en créer un second ; Talent retient
ce choix.

**Lendosphere** est un seul compte, qui vaut l'argent disponible plus le capital prêté. Seuls les versements (des
virements, qui attendent leur autre côté) et les intérêts sont repris. Un prêt à un projet et le capital remboursé
restent dans le compte : ils ne sont ni montrés ni comptés. Le fichier ne dit aucun solde : donnez le solde de départ,
et Talent n'a rien à quoi comparer le sien.

Le fichier de Lendosphere ne nomme pas le compte : si vous en importez un second, Talent propose le dernier que vous
avez choisi. Dans l'aperçu, touchez **Changer**, puis **Créer un nouveau compte** la première fois (donnez-lui un autre
nom), ou choisissez le bon compte, et vérifiez-le à chaque import. Donnez ces fichiers un à un : choisis ensemble, ils
peuvent être écrits sur le même compte sans question.

## Relevés en PDF

Choisissez le PDF tel que la banque le donne, depuis un ordinateur ou un téléphone. Talent reconnaît le relevé mensuel
de carte Viseca et le relevé Reka. Un relevé d'une autre banque est lu de façon **approximative** : les tiers, le sens
et parfois la devise sont devinés à partir des mots. Signalez-le alors sur
[go-bankfiles](https://github.com/fjacquet/go-bankfiles/issues), avec le nom de la banque et ce qui a été mal lu, sans
jamais joindre un vrai relevé.

L'aperçu dit d'abord **ce qui a été lu** : le nombre de lignes, leur somme quand le document n'imprime aucun total,
sinon chaque total ou solde imprimé à côté de celui que donnent les lignes, dans le sens du document, avec l'écart.
Viennent ensuite les lignes rejetées. **Saisir cette ligne** ouvre la saisie avec la date, le montant et la devise qui
ont été lus ; complétez le reste. Les fichiers suivants d'un lot sont gardés.

Quand un écart existe, quand le document ne prouve rien, ou quand la banque n'est pas connue, comparez les lignes avec
le document et cochez **J'ai comparé les lignes avec le document** : sans cela, rien n'est écrit, et un lot s'arrête à
ce fichier.

Un PDF protégé par un mot de passe, ou dont le texte ne se lit pas de façon sûre (un relevé scanné), est refusé. Un
PDF fait 10 Mo, 50 pages, 1 Mio de texte et 5 000 lignes au plus.

Le relevé Viseca de plusieurs cartes va tout entier dans **un seul compte**. Si votre CSV mettait chaque carte dans son
compte, ne donnez pas le PDF : les paiements de la deuxième carte seraient écrits une seconde fois sur le premier, sans
question. Gardez le CSV, ou réunissez les cartes dans un compte. Le paiement de la facture (« Votre paiement ») n'est pas
une ligne du PDF : il vient du relevé du compte qui la paie.

### Le même mois en CSV et en PDF

Viseca ne nomme pas la carte de la même façon dans les deux fichiers : Talent propose le compte que vous avez choisi
pour l'autre format, et le demande si vous en avez choisi plusieurs. Ce compte proposé reste **à vérifier** : la carte
peut être une autre. Un lot s'arrête à ce fichier tant que vous ne l'avez pas vu ; touchez **Changer** pour le confirmer
ou en prendre un autre. Après un import, Talent retient le choix. Rien ne dit avec certitude qu'un paiement est le
même : il est **demandé**. Un paiement des comptes ne répond qu'à une ligne : de trois paiements égaux (même jour, même
texte, même bénéficiaire) dont deux sont déjà là, deux sont demandés et le troisième est nouveau. Toute autre ligne du même montant, à
trois jours près, est demandée aussi : ce peut être elle qui est déjà là.

## Un CSV inconnu

La première fois, indiquez la colonne de chaque champ, l'écriture de la date, le signe des décimales
et, s'il n'y a pas de colonne pour elle, la devise. Les premières lignes montrent ce que Talent lira.
Le choix est retenu au premier import écrit, pour les fichiers qui ont les mêmes titres de colonnes.
Une ligne placée au-dessus des titres et qui se lit comme un mouvement est mise de côté : elle est
montrée avec les lignes illisibles, et le reste du fichier est lu.
Si le fichier ne nomme pas de devise et que vous avez des comptes en plusieurs devises, Talent la fait
confirmer à chaque fois. **Corriger les colonnes**, dans l'aperçu, les redemande ; après un rechargement
de la page, choisissez à nouveau le fichier.

## Un compte inconnu

Le compte est créé avec ce que dit le fichier, et vous pouvez tout corriger avant : nom, type, solde et
date de départ. Vous pouvez aussi choisir un compte existant de la même devise. Quand le fichier donne
l'IBAN, Talent propose le nom et le site de la banque ; si le champ du site reste rempli, il y cherche le
logo.

Dans l'aperçu, **Changer** permet de prendre un autre compte, ou d'en créer un si le fichier ne nomme pas
lui-même le compte. Après l'annulation d'un import, un tel fichier redemande son compte : vérifiez s'il
existe déjà avant d'en créer un.

## Revolut : un seul IBAN, plusieurs comptes

Revolut donne un IBAN, mais tient un solde par poche et par devise. Talent fait donc **un compte par poche et par
devise** : par exemple courant CHF, courant EUR et épargne CHF. Les titres et la crypto ont leurs propres comptes. Il n'y a
rien à créer d'avance : l'aperçu propose chaque compte, une nouvelle devise comprise. Rangez-les ensuite dans un même
groupe, et donnez un autre nom à l'épargne, proposée sous le même nom que le courant.

Exportez les trois fichiers (comptes, titres, crypto) jusqu'au même jour, et importez **les comptes d'abord**.

- Un change, un virement vers une poche ou un versement vers les titres se relient à leur **heure**, même entre deux
  devises.
- Le relevé du **Robo-Advisor** (« To Robo portfolio ») se lit comme celui des titres. Le fichier ne dit pas de quel
  portefeuille il vient : dans l'aperçu, touchez **Changer** pour lui créer son propre compte la première fois, et vérifiez le
  compte les fois suivantes.
- Un achat ou une vente de crypto est payé par une poche. Talent le relie à cette ligne : le compte de crypto garde un solde
  à zéro, et le débit de la banque dit si les frais étaient compris dans la valeur.
- Sans cette ligne, l'achat ou la vente n'est pas ajouté et l'aperçu le dit. Importez le relevé des comptes qui manque,
  puis redonnez le même fichier de crypto. De même si la banque dit un autre montant : Talent le montre et demande. **L'ajouter quand même** l'écrit seul : son argent manquera au compte de crypto.
- Les mises et retraits de staking ne changent pas ce que vous détenez : ils sont montrés et ne sont pas écrits.

Talent cherche l'autre côté d'un virement **pendant un import**, parmi ce qui est déjà là. L'ordre des fichiers ne compte
donc pas, sauf pour la crypto. Deux côtés déjà dans vos comptes sans être reliés se retrouvent ensuite : voir
[Relier les virements](#relier-les-virements).

## Relier les virements

Quand un virement a ses deux côtés dans vos comptes sans que Talent les ait reliés, il compte comme une dépense et un
revenu, ou reste en attente. **À faire** le dit, et **Virements à relier** (aussi dans **Banque**) les montre :

- **Les sûrs** : les deux côtés sont déjà des virements, de montants opposés à trois jours près ou du même instant, et une
  seule paire est possible. **Relier les sûrs** les traite d'un coup.
- **À confirmer** : un côté est classé en dépense ou en revenu, plusieurs paires conviennent, ou les montants diffèrent
  un peu (2 % et 10 au plus). L'écart devient alors des frais.
- **Ce n'est pas un virement** : la paire n'est plus proposée, à vous seul. **Défaire**, juste après, la remet.

Une opération reliée perd sa catégorie et ne compte plus dans les budgets ; les soldes ne changent pas. Un seul **Défaire**
reprend tout ce qui a été relié d'un coup. Seuls les comptes que vous pouvez modifier sont regardés. Une opération d'un relevé
validé ne change pas : la liste dit quel relevé déverrouiller.

Un achat de **crypto** importé avant la version 0.21, ou ajouté sans sa ligne de banque, y figure aussi : le relier fait
venir l'argent de la poche qui l'a payé, et corrige son coût si la banque comprenait les frais. Seule la personne qui l'a
importé peut corriger ces frais.

## Titres et crypto

Talent reconnaît à leurs titres de colonnes les exports de Selma (en anglais ou en français), de Revolut
pour les actions et de Revolut pour la crypto (l'export en français : en anglais, ses lignes ne sont pas
reconnues). Ils vont dans un compte **Titres et crypto**, un par
devise, et suivent les mêmes étapes : aperçu, validation, annulation.

- Un achat, une vente ou un dividende devient un [mouvement](titres.md) et son opération ; une récompense
  de crypto, un mouvement sans argent. Les versements, retraits et frais sont des opérations ordinaires ;
  un versement ou un retrait est un virement qui attend son autre côté.
- Un droit de timbre s'ajoute aux frais de l'achat ou de la vente, et entre ainsi dans le coût moyen. Il s'ajoute
  d'abord quand il n'y a qu'un mouvement de ce titre ce jour-là et qu'il ne nomme pas une autre quantité ; avec
  plusieurs mouvements, quand une seule quantité correspond. Quand cela le laisse seul, son taux légal, 0,15 % ou
  0,075 % du montant au centime près, le donne au mouvement qui seul convient et qu'aucun autre droit ne concerne. Un
  impôt retenu s'ajoute à son dividende quand il y en a un de chaque ce jour-là. Sinon c'est une opération à part.
- Un droit de timbre ou un impôt qui manquait à un mouvement déjà importé, qu'un fichier plus complet
  apporte, est ajouté comme une opération à part. Mais tant que les comptes portent, sur les mouvements de ce titre et
  de ce jour, de l'argent que le fichier n'explique pas, aucun droit de ce jour n'est écrit : ce peut être cet argent.
  La ligne est alors refusée (un mouvement encore nouveau n'est pas écrit non plus), comme « droit de timbre ou
  impôt peut-être déjà compté ce jour-là ». Une ligne dont le montant diffère
  pour une autre raison est refusée, et la différence est dite.
- Les titres sont retrouvés par leur ISIN, sinon leur symbole, dans le même compte. Ceux que l'import va
  créer sont annoncés avant la validation. Un export Selma en anglais ne donne pas de nom : le titre porte
  son ISIN jusqu'à un export en français, ou jusqu'à ce que vous le nommiez. Un nom que vous avez saisi
  n'est jamais remplacé.
- Le même mouvement n'est pas écrit deux fois : même fichier, fichiers qui se recouvrent, export en
  anglais puis en français, ou saisie à la main. En cas de doute, Talent demande.
- Une vente de plus que ce que Talent détient à cette date est mise de côté, avec sa raison : le fichier
  commence au milieu de l'histoire. Son argent n'est pas dans le solde, et l'aperçu le dit. Importez les
  fichiers plus anciens, ou saisissez une « Entrée de titres », puis redonnez le même fichier.
- Un fichier qui commence avant le départ du compte propose **Reculer le départ du compte**, avec le solde
  à ce jour-là : zéro reste zéro, un solde que vous aviez saisi reste vrai à sa date. Annuler l'import remet
  le départ où il était. La proposition n'est pas faite si un relevé du compte est validé.
- Si la banque est déjà importée, chaque versement demande s'il est le même virement : **Accepter les
  virements** répond d'un coup à ceux qui n'ont qu'une opération possible. Pour plusieurs années, importer
  d'abord les titres est le plus court : les lignes de la banque les rejoignent ensuite.
- Une ligne d'un type que Talent ne connaît pas, un achat sans quantité, une mise ou un retrait de staking, ou une
  récompense dont rien ne dit la devise est montré et n'est pas écrit.

Annuler l'import retire les mouvements, les opérations et les titres qu'il a créés. Un titre qui a reçu
depuis un mouvement ou un cours reste. Si une vente saisie depuis repose sur cet import, Talent refuse.

## Reprendre l'historique d'une autre application

**D'abord l'export CSV de l'ancienne application, ensuite les relevés de la banque.**

Dans les colonnes, cochez **Historique d'une autre application** (proposé quand le fichier a une colonne
de catégorie). Le compte, la catégorie, la note et le numéro d'opération ont leur colonne. Les lignes d'un
même numéro, le même jour, forment une opération ventilée. Deux lignes du même jour, de montants opposés,
sur deux comptes du fichier et de même catégorie, forment un virement. Chaque compte du fichier devient
un nouveau compte ou un compte existant : **donnez-lui son solde de départ**, que l'export ne dit pas.
Chaque catégorie du fichier devient une catégorie existante, une nouvelle, ou aucune ; le choix est
retenu. **Le nom d'une catégorie est visible de toute la famille**, même venu d'un compte privé. Une
opération que Talent a déjà au même montant et au même jour est demandée, et aussi à trois jours près
quand un relevé la tient.

Importez ensuite les relevés, tous à la fois si vous voulez : ils sont triés par période, et **Importer
les fichiers sans doute** les écrit l'un après l'autre (quitter l'import arrête après le fichier en cours
d'écriture) jusqu'au premier qui demande une réponse ou un
coup d'œil : par exemple un fichier qui ne nomme pas son compte, quand vous en avez plusieurs dans sa
devise.

Chaque ligne de banque se relie à l'opération reprise de même montant, à trois jours au plus, quand il y
en a autant des deux côtés, les dates dans l'ordre, sinon à date égale. Toute autre ligne qui pourrait être
une opération reprise est demandée, même si celle-ci est déjà reliée. La question le dit alors, avec le
jour de la ligne de banque : s'il y a eu deux paiements, ajoutez la nouvelle.

Si l'opération reprise n'a pas les frais que la banque compte, n'importez pas la ligne, corrigez le montant
de l'opération pour qu'il soit celui de la banque, puis donnez à nouveau le même fichier : la ligne s'y
relie.

**Contrôle de l'historique** montre ensuite, compte par compte et mois par mois, le solde de Talent face à
celui du relevé, les mois sans relevé et les opérations reprises qui ne sont dans aucun relevé. Les soldes
des relevés sont ceux de vos propres imports.

## Catégories proposées par une IA

Si la personne qui héberge a [réglé un service d'IA](vie-privee.md#ce-qui-sort-du-serveur), l'aperçu
montre le bouton **Proposer des catégories** quand des achats par carte n'en ont pas. Seuls partent le
nom des commerçants payés par carte et la liste des catégories de départ ; le bouton le rappelle. Il faut
que le relevé dise que la ligne est un paiement par carte : un CSV dont vous avez choisi les colonnes ne
propose rien. Chaque proposition est marquée comme telle, et vous pouvez changer la catégorie avant de
l'accepter, une à une ou toutes. Une proposition acceptée devient un
[nom connu](categories.md#les-noms-connus) de la famille. Si le service ne répond pas, l'import reste
possible sans lui.

## Vérifier

![L'aperçu d'un relevé : trois opérations à ajouter, deux déjà saisies](images/importer.webp)

Seuls les doutes demandent une réponse : deux saisies possibles pour la même ligne, un virement entre
vos comptes, une opération peut-être déjà venue d'un autre fichier. Le reste est listé par jour. Sur
une ligne nouvelle, vous pouvez changer la catégorie, refuser une liaison ou un virement proposé, ou ne
pas l'importer. Une ligne illisible est montrée avec sa raison et son texte.

Dans un CSV, ou le PDF d'une banque inconnue, une ligne du premier ou du dernier jour peut passer à tort pour déjà importée, quand un
autre fichier a coupé cette journée en deux. Talent l'annonce au-dessus de la liste, et **L'ajouter
quand même** la reprend.

Si les comptes changent pendant que vous vérifiez, Talent n'écrit rien : il montre l'aperçu à jour et
garde vos réponses.

## Après l'import

Talent compare son solde avec celui de la banque, quand le fichier le donne. Un écart peut venir d'une
saisie absente du relevé, d'une ligne non importée, d'un solde de départ à corriger ou d'une période
dont le relevé manque. De là, vous rejoignez les opérations sans catégorie et les virements qui
attendent leur autre côté.

Le détail d'une opération montre le texte de la banque.

Si l'import a relié une ligne à la mauvaise saisie, ouvrez celle-ci, **Détacher de la banque**, puis
reliez la ligne à la bonne depuis **Lignes à relier** : voir [Contrôler avec la banque](controler.md).

## Revenir en arrière

**Annuler cet import**, ou **Retirer** dans la liste des imports, retire tout le fichier : les opérations
ajoutées sont supprimées, les saisies reliées redeviennent comme avant. **Défaire**, juste après un
import, fait de même. Talent refuse si une de ces opérations a été modifiée depuis ou fait partie d'un
relevé validé, ou si un compte concerné est clôturé. On ne peut pas retirer une seule ligne. Un compte créé
par l'import reste. La liste ne sert qu'à cela : les doublons sont reconnus sans elle. Effacer un compte avec tout ce qu'il
contient enlève aussi ses imports.
