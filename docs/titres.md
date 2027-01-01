# Titres et crypto

Un compte de type **Titres et crypto** est un compte comme les autres : il a une devise, et son solde
est l'argent disponible chez le courtier. S'y ajoutent des **positions**, une par titre ou crypto.
Acheter déplace de l'argent vers une position ; vendre fait l'inverse.

## Commencer

1. **Comptes**, « Nouveau compte » (sous **⋯** sur un téléphone), type « Titres et crypto ». Le solde au départ est l'argent
   disponible ce jour-là.
2. Sur la page du compte, **Nouveau titre** : donnez le **symbole ou l'ISIN** (par exemple `BTC` ou
   `CH0012032048`), puis **Chercher**.
3. Choisissez la cotation. Chacune montre son nom, sa nature (titre ou crypto), sa place, sa monnaie et
   son dernier cours ; rien n'est choisi d'avance. Pas la bonne ? Donnez l'ISIN ou le symbole complet,
   par exemple `NESN.SW`.
4. Dites comment l'ajouter : **Je l'achète avec ce compte** (un mouvement **Achat** : l'argent sort, les
   frais peuvent être donnés) ou **Je le détiens déjà** (l'argent ne bouge pas). Depuis **+**, l'achat
   est proposé en premier ; depuis la page du compte, « Je le détiens déjà ».
5. Donnez la **quantité**, la date **depuis le**, et le montant dans la monnaie de la
   cotation. Sous le coût, un bouton reprend la valeur au cours de ce jour (ou du dernier jour coté,
   sept jours au plus avant). **Enregistrer**.

Le titre, sa cotation et son historique sont créés ensemble. Avec « Je le détiens déjà », la quantité
est enregistrée comme une « Entrée de titres » et le titre peut être ajouté sans quantité, donc sans
mouvement.

- Un titre déjà dans le compte (même cotation, sinon même ISIN) n'est pas créé deux fois : l'entrée s'y
  ajoute, et l'écran le dit. S'il est tenu dans une autre monnaie que la cotation choisie, sa cotation
  reste à choisir sur sa page.
- Après une division entre la date donnée et aujourd'hui, aucun coût n'est proposé : donnez la quantité
  de ce jour-là.
- Une date avant le départ du compte est refusée. Si vous avez le compte en main, **Faire commencer le
  compte le …** marque ce choix ; rien n'est écrit avant **Enregistrer**. Si le mouvement déplace de
  l'argent, **Solde ce jour-là** est rempli pour que le solde d'aujourd'hui ne change pas ; corrigez-le
  s'il le faut. Avec un relevé validé, le solde de départ ne change pas : l'écran dit ce que devient le
  solde d'aujourd'hui.
  La date du compte et le mouvement sont écrits ensemble : un mouvement refusé ne change rien, et
  « Défaire » reprend les deux (ou aucun, si le solde de départ a été changé depuis).
- **Saisir à la main**, sur l'écran de recherche, quand aucune cotation n'est la bonne. Rien trouvé,
  cours automatiques éteints ou refusés par Yahoo : le même formulaire s'ouvre (nom,
  symbole, ISIN, nature, devise), avec ce que vous avez tapé. Saisissez ensuite un mouvement « Entrée de
  titres ».

Les exports de Selma et de Revolut s'[importent](importer.md#titres-et-crypto) au lieu d'être saisis.

## Depuis « + »

Choisissez un compte de titres et crypto : **Titres** est proposé (achat, vente, dividende, entrée de
titres…), avec le titre en premier et « Nouveau titre ou crypto… » au bout de la liste ; rien de détenu,
l'ajout s'ouvre aussitôt. **Argent** rend le formulaire habituel (dépôt, frais, virement). Le montant et
la date déjà saisis restent quand vous passez de l'un à l'autre. Depuis la page d'un compte ou d'un
titre, **+** les choisit d'avance. « Titres » demande le réseau.

## Les mouvements

| Mouvement | Ce qu'on saisit | L'argent du compte |
| --- | --- | --- |
| Achat | quantité, montant hors frais, frais | sort, frais compris |
| Vente | quantité, produit avant frais, frais | entre, frais déduits |
| Dividende | montant brut, impôt retenu | entre, impôt déduit |
| Division | nouvelles unités pour anciennes | rien |
| Entrée ou sortie de titres | quantité, et le coût pour une entrée | rien |
| Récompense (crypto) | quantité | rien |
| Frais en crypto | quantité | rien |
| Échange (crypto) | quantité cédée, quantité reçue, valeur | rien |

Le formulaire garde le dernier titre saisi, place le curseur dans la quantité et enregistre avec la
touche Entrée. Il propose le montant au dernier cours connu : rien n'est repris sans le bouton.

Si le titre est coté dans une autre devise que le compte, saisissez aussi ce que le compte a payé ou
reçu : Talent ne convertit jamais.

Un achat, une vente ou un dividende créent une opération sur le compte. Elle se pointe
et se relie à une ligne de banque comme les autres (un compte de titres ne se
[contrôle pas avec la banque](controler.md)), mais elle ne se modifie, ne
s'annule et ne se supprime que depuis le mouvement. « Défaire » reprend les deux ensemble.

- Un achat ou une vente n'est **ni une dépense ni un revenu**.
- Un dividende est un revenu (« Revenus Financiers ») ; l'impôt retenu est une dépense (« Impôts »).
  Si votre famille les a nommées autrement, un dividende reprend la catégorie du
  précédent sur ce compte ; à défaut, la ligne reste sans catégorie. Depuis son opération, on change la catégorie, le
  tiers et la note d'un dividende. Quand le titre est coté dans une autre devise
  que le compte, l'opération ne porte que le montant net reçu.
- Vendre ou sortir plus que ce que vous détenez est refusé, à n'importe quelle date.
- Des frais de garde sans quantité sont une opération ordinaire (« Frais Bancaires »).

## Les chiffres

- **Coût moyen**, frais d'achat compris. Une vente ne le change pas.
- **Gain réalisé** : produit net de la vente moins le coût moyen de ce qui est vendu. Des frais payés
  en crypto sont comptés en perte.
- **Gain latent** : valeur moins coût restant.
- Une récompense entre au cours de son jour ; sans cours ce jour-là, à coût nul, et la page le dit.

## Ma bourse

![Ma bourse : la valeur et le gain, avec leur courbe](images/titres.webp)

La page **Ma bourse** (**Placements > Ma bourse**, adresse `/portfolio` ; aussi depuis **Vérifier** et depuis
l'accueil) réunit les positions de tous les comptes que vous lisez,
dans le total ou non, par devise du cours. En haut, par devise, la courbe de leur valeur sur **1 mois**,
**1 an** ou **Tout**. Puis, pour chaque position : la valeur, et le gain (valeur moins coût
restant) avec sa part du coût. Un titre sans cours n'est pas compté ; un titre dont le coût est dans une
autre devise que son cours compte dans la valeur, pas dans le gain. La page dit les deux. Un compte dont
vous ne voyez que le solde n'y est pas, et les positions vendues non plus : une devise où tout est vendu
disparaît. Sur ordinateur, c'est un tableau : touchez un titre de colonne pour trier, et encore pour
inverser. Sans réseau, la page ne s'affiche pas.

À partir de deux positions, deux cartes la complètent : **Répartition** donne la part de chacune dans la
valeur (les dix plus grosses, les autres ensemble), **Gains** met les gains à droite de zéro et les pertes à
gauche, sur la même échelle. Montants masqués, les parts restent et les barres des gains ne sont plus
dessinées. Les prix unitaires s'affichent avec quatre décimales au plus (six chiffres sous 1).

Quand des titres de comptes que vous pouvez modifier n'ont pas de [cotation](#les-cours-automatiques), la
page le dit : **Choisir les cours** les prend l'un après l'autre.

### Sur l'accueil

Le bloc **Ma bourse** est sur l'[accueil](utiliser.md#laccueil), téléphone compris. Par devise : la valeur,
la variation depuis le cours précédent, la courbe d'un an, puis les trois titres qui ont le plus bougé, en
hausse ou en baisse (une flèche et un signe le disent). **Tout voir** mène à la page, qui seule donne le
gain et toutes les positions.

- **La variation ne compte que les cours** : pour chaque position détenue aujourd'hui, la quantité
  d'aujourd'hui fois l'écart entre ses deux derniers cours, divisions de titres corrigées. Un achat n'y
  change rien : le prix payé n'est pas un cours ici.
- **N'y entrent pas**, ni dans les trois titres : une position sans deux cours, au dernier cours signalé
  ancien, dont les deux cours sont trop éloignés l'un de l'autre selon la même règle, ou dont une division
  annoncée n'est pas encore saisie (elle montrerait une fausse chute). Si aucune position n'y entre, il n'y
  a pas de variation.
- « Cours précédent » et non « hier » : la bourse ferme le week-end, la crypto non.
- **La courbe dit une valeur**, pas un gain : elle monte aussi quand vous achetez. Elle garde le passé des
  comptes clôturés, pour qu'un changement de courtier ne ressemble pas à une chute.

## Les marchés

Sur l'accueil, une carte montre le **SMI**, le **S&P 500** et le **Bitcoin** (en dollars) : la variation
entre les deux dernières clôtures, en pour cent, et une petite courbe d'un mois. Ce ne sont pas des cours en
direct : la carte dit **Dernière clôture** et sa date. Chaque famille la voit, avec ou sans titres. Un
indice sans clôture récente n'y figure pas ; la carte manque si les cours automatiques sont éteints, sans
réseau, ou si Yahoo Finance n'a rien donné. L'accueil n'attend pas Yahoo : la carte paraît quand les cours
sont là.

## Les cours

Saisissez un cours sur la page d'un titre, ou importez un fichier CSV dont la première ligne nomme
les colonnes `ISIN` ou `symbol`, `date`, `price` (ou `cours`) et `currency` (ou `devise`). Un cours vaut
pour toutes vos positions de même ISIN, sinon de même symbole, dans la même devise. Un achat ou une
vente donne aussi un cours, que la saisie ou le fichier remplace.

Un cours est celui d'une unité **au jour dit** : après une division, les cours d'avant sont
recalculés pour les nouvelles unités. Saisissez ou importez donc le cours qu'avait le titre ce jour-là,
pas un cours corrigé des divisions. Sur un compte clôturé, plus de cours ni de changement de nom.

Un cours de plus de cinq jours ouvrés (trois jours pour une crypto) est signalé comme ancien.

La page d'un titre montre la [courbe](utiliser.md#lire-une-courbe) du cours, dans la monnaie du
dernier cours, avec vos achats (point plein) et vos ventes (point creux). Les cours d'avant une division
y sont recalculés pour les unités d'aujourd'hui. Il faut au moins deux cours. L'écart depuis le début est
donné aussi en pour cent. Un jour sans nouveau cours garde le dernier connu, et sa date est dite. Sous la
courbe, les mouvements du jour choisi, ou de la période que couvre le point. Quand une cotation est
choisie, **Voir … sur Yahoo Finance** ouvre sa page dans un autre onglet : rien ne part avant ce clic.

## Les cours automatiques

Talent demande les cours à **Yahoo Finance** (« Cours fournis par Yahoo Finance »), à l'ouverture, au
plus une fois par jour et par position, et seulement pour les titres détenus (les trois indices des
[marchés](#les-marches) mis à part). Il n'y a rien à faire chaque
jour. Un titre ajouté par son symbole a déjà sa cotation.

Pour un titre détenu qui a un ISIN mais pas de cotation (importé d'un relevé, par exemple), Talent la
choisit **de lui-même**. Quand une personne qui a le droit « Édition » ouvre l'accueil ou les positions, il envoie
l'ISIN à Yahoo Finance, au plus une fois par jour et par position (et de nouveau après un redémarrage).
Yahoo Finance ne connaît pas tous les ISIN, même de titres qu'il cote : dans ce cas, Talent demande les
symboles de cet ISIN à l'annuaire public **OpenFIGI**, puis leur cours à Yahoo Finance. Un titre que Yahoo
Finance ne cote pas du tout reste sans cours automatique. Il retient, dans cet ordre :

1. une cotation dans la monnaie du titre, dont le cours au jour d'un prix connu (le dernier achat ou la
   dernière vente, sinon le dernier cours saisi ou venu d'un fichier) s'en écarte de 5 % au plus. Pour un
   titre en francs sans cotation en francs parmi les réponses, il essaie aussi la bourse suisse (le même
   code suivi de `.SW`) : ce code n'est qu'une supposition, retenue seulement si le cours concorde ;
2. sinon la première cotation que donne la recherche par l'ISIN, **quelle que soit sa monnaie** : l'ISIN
   prouve que c'est le même titre, et son cours et sa monnaie sont comptés tels quels, sans conversion.

Un titre **sans ISIN** (Revolut ne donne que le symbole) est cherché de même par son symbole. Un symbole ne prouve rien :
seule la première règle vaut, monnaie et cours. Une crypto sans cotation reste à choisir à la main.

Sans prix connu, sans réponse, si la nature diffère (titre ou crypto) ou si une division est venue depuis,
rien n'est choisi. Le choix paraît dans l'historique sous le nom de cette personne, et **Changer** le
corrige. Une cotation choisie par une personne n'est jamais changée.

Pour les autres, une fois par position : sur la page du titre, **Choisir la cotation**. Talent cherche par
l'ISIN, sinon par le symbole, et montre pour chaque cotation son nom, sa place, sa monnaie et son
dernier cours ; celle de la monnaie du compte vient en premier. Pour un titre en francs cherché par
l'ISIN, sans réponse en francs, il propose aussi celle de la bourse suisse (`.SW`) : comparez son cours,
car le même code peut désigner un autre fonds. Comparez avec le prix de votre dernier
mouvement, puis touchez la bonne. Si rien ne convient, saisissez le symbole tel que Yahoo Finance
l'écrit (par exemple `NESN.SW` ou `BTC-USD`). **Changer** corrige un mauvais choix, et **Pas de cours
pour ce titre** arrête les demandes. Ce choix demande le droit « Édition ». Quand plusieurs titres d'un
compte attendent leur cotation, **Choisir les cours**, sur la page du compte, les prend l'un après
l'autre : un geste par titre, avec **Passer** et **Arrêter**.

- Tant que la cotation n'est pas choisie, aucun cours n'est gardé. La première fois, les
  cours remontent au premier mouvement ; ensuite, seuls les jours manquants sont demandés.
- Un cours saisi ou venu d'un fichier l'emporte sur le cours automatique du même jour.
- Le cours garde la monnaie de sa cotation : la valeur est dans cette monnaie, **sans conversion**. Si
  le coût est dans une autre, la page du titre et les listes montrent les deux et disent qu'aucun gain
  n'est calculé. Les cours en pence sont
  ramenés en livres.
- Quand Yahoo Finance annonce une division qu'aucun mouvement ne dit, la page du titre et celle du
  compte l'affichent (« Yahoo Finance annonce une division 4 pour 1 le 5 mars ») : la valeur peut être
  fausse jusque-là. **Saisir la division** ouvre le mouvement prérempli ; **Ce n'est pas le cas** la
  masque pour de bon. Saisie à une date voisine (cinq jours ouvrés au plus) avec le même rapport, la
  division compte dans les valeurs au jour annoncé par Yahoo, sauf si un autre mouvement du titre se
  trouve entre les deux dates : la date saisie compte alors, et la page propose de la corriger. N'écartez
  l'annonce que si la division n'a pas eu lieu : si vos quantités la comprennent déjà sans mouvement de
  division, la valeur et le patrimoine d'avant cette date comptent les nouvelles unités aux anciens cours.
- Le service n'est pas officiel et Yahoo n'a aucun lien avec Talent. Il peut changer, refuser ou
  s'arrêter : le dernier cours reste, avec sa date, et après un refus Talent attend le lendemain.
- **Ce qui part chez Yahoo** : les symboles suivis, le symbole ou l'ISIN que vous cherchez, l'ISIN ou, à défaut, le symbole d'un
  titre détenu sans cotation, les trois
  symboles fixes des [marchés](#les-marches), et une date (celle donnée à l'ajout d'un titre, ou du premier
  mouvement). Voir
  [Vie privée](vie-privee.md#ce-qui-sort-du-serveur). **Chez OpenFIGI** : seulement un ISIN que Yahoo ne
  connaît pas. La personne qui héberge peut tout éteindre. Un visiteur de la
  démonstration ne cherche aucune cotation.

## Dans les totaux

La valeur des positions s'ajoute à l'argent dans le total des comptes et le patrimoine, devise par
devise, sans conversion. Sans cours, la position n'est pas comptée et le total la nomme : jamais de
zéro à sa place. Avec le droit « Solde », on voit l'argent et la valeur totale par devise, jamais les
titres.
