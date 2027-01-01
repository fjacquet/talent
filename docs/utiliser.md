# Utiliser

## Se repérer

Les écrans sont rangés en six **espaces**, un par métier. Ordinateur et téléphone les nomment de la même
façon et dans le même ordre.

| Espace | Écrans |
| --- | --- |
| **Au quotidien** | Opérations, Remboursements attendus, Tiers |
| **Banque** | Importer, [Contrôler](controler.md), Lignes à relier, [Virements à relier](importer.md#relier-les-virements), Noms connus |
| **Budget** | Budgets, Objectifs, [Projets](projets.md), [Échéances](echeances.md), Paiements réguliers, Prévision |
| **Placements** | Ma bourse, Prévoyance |
| **Bilans** | Dépenses et revenus, Patrimoine net, Bilan annuel, Dossier impôts |
| **Réglages** | Famille, Catégories, Sites et logos, Exporter mes données |

**À faire** et **Comptes** ne sont dans aucun espace : ils servent à tous. Chaque espace a sa page : ce qui
y reste à faire, ce que l'on y crée ou importe, puis ses écrans.

### Sur un ordinateur

Une colonne à gauche a, de haut en bas : **Nouvelle opération**, **À faire** avec le nombre de choses qui
attendent, **Accueil**, les espaces, **Comptes** et, en dernier, **Réglages**. Le nom d'un espace ouvre sa page, la flèche montre ses
écrans. L'espace de l'écran affiché est déplié, et l'appareil retient les autres. Sous **Comptes**, des
raccourcis mènent à chaque compte qui n'est ni masqué ni clôturé, avec son solde. Sur un écran très large,
les filtres de **Opérations** restent ouverts à droite de la liste.

### Sur un téléphone

Le menu du bas a deux formes. La forme **simple**, celle du départ, sert à vérifier, saisir et simuler :

**Accueil**, **Vérifier**, **+** (saisir), **Simuler**, **Avancé**

- **Vérifier** : le total de chaque devise, **Chercher** une opération, les comptes et leurs soldes, la
  prévoyance, **Ma bourse** et les cinq dernières opérations.
- **Simuler** : l'écran **Prévision**, avec le [reste à vivre](#le-reste-a-vivre), la courbe et
  [Et si…](rapports.md#et-si). Il demande le réseau.

**Avancé** passe au menu complet, et **Simple** revient au menu court :

**Accueil**, **Espaces**, **+**, **Comptes**, **Simple**

**Espaces** liste les six espaces et tous leurs écrans. L'appareil retient le choix. Seul le menu change :
les écrans sont les mêmes, et un lien vers un écran du menu complet marche aussi avec le menu simple. La
roue dentée des **Réglages** est en haut à droite de l'accueil, de **Vérifier**, de **Simuler**, de
**Espaces** et de **Comptes**.

### Dans chaque écran

D'abord la réponse (un total, un solde, la prochaine échéance), puis ce que l'on peut faire maintenant, puis
le détail. Ce qui est rare (créer, modifier, importer, imprimer) est en haut à droite : des boutons sur un
ordinateur, le bouton **⋯** (**Autres actions**) sur un téléphone.

## L'accueil

![L'accueil sur un ordinateur : la situation par devise, le reste à vivre, la bourse, les dépenses du mois et ce qui vient](images/accueil.webp)

L'accueil répond d'abord à ces questions.

- **Ma situation** : le total de chaque devise, comme sur la page Comptes, et ce qu'il a fait **depuis un
  mois**. L'écart ne compare que ce qui existait aux deux dates : un compte ou un titre ajouté depuis n'est
  pas un gain, et une ligne sous les chiffres dit ce qui est laissé de côté. La toucher (sur un ordinateur,
  **Patrimoine net**) ouvre le [patrimoine net](rapports.md#patrimoine-net).
  **Réglages**, « Ma situation », permet de tout voir **dans une seule monnaie** (CHF, EUR, USD ou GBP) : un total et une
  courbe, chaque montant converti au cours de son jour. La courbe bouge donc aussi avec les monnaies. Une monnaie sans cours
  est laissée de côté et nommée. Un compte dont vous ne voyez que le solde est dans le total, pas dans la courbe. Sans réseau,
  chaque monnaie est montrée à part. Les autres écrans restent par devise, et ce choix vaut pour vous seul, sur tous vos appareils.
- **Reste à vivre** : [ci-dessous](#le-reste-a-vivre).
- **Mon budget** : **Dans le budget**, **sauf** certaines lignes, ou **Au-dessus de** tant, en comptant ce
  qui est dépensé et ce qui est [encore prévu](budgets.md). Une ligne dépasse quand les deux ensemble
  passent son montant, report compris.

- **Ma bourse** : par devise, la valeur, la variation depuis le cours précédent, la courbe d'un an et les
  trois titres qui ont le plus bougé. Voir [Ma bourse](titres.md#sur-laccueil).
- **Les marchés** : le SMI, le S&P 500 et le Bitcoin à leur dernière clôture. Voir
  [Les marchés](titres.md#les-marches).

Sur un téléphone, l'accueil s'arrête là, avec le lien **À faire** (« 5 choses à faire ») et, quand un rappel
tombe, **À venir** (trois échéances au plus). Les comptes et les dernières opérations sont dans
**Vérifier**, ou dans les espaces avec le menu complet.

Sur un ordinateur, les blocs disent plus : la courbe de l'année, chaque ligne de budget avec le dépensé, le
prévu et le montant, ce qui est à mettre de côté ce mois et les remboursements attendus. S'y ajoutent les
comptes passés sous leur [solde minimal](echeances.md#solde-minimal), la prévoyance,
les dépenses et les revenus du mois, ce qui vient dans les quinze
jours et les dernières opérations. Sans réseau, **Ma situation** ne montre que le total, sans évolution, et
les blocs du reste à vivre, du budget, de la bourse et des marchés n'y sont pas.

**Pas de courbe pour ce qui vaut zéro** : une devise dont le total est de zéro aujourd'hui, et où aucun
compte ni titre compté ne vaut autre chose, n'a pas de courbe sur l'accueil, dans le patrimoine ni dans Ma
bourse. Ses chiffres restent écrits, même à zéro. 10 000 sur un compte et 10 000 de dette font zéro mais
gardent leur courbe. Un titre sans cours n'est pas un zéro : sa devise reste, et le dit. Si tout est à zéro,
la devise du premier compte garde sa courbe. Son passé reste sur la page de ses comptes.

## Le reste à vivre

![Le reste à vivre sur un téléphone, avec le calcul ligne par ligne](images/reste-a-vivre-telephone.webp){ width="300" }

Sur l'accueil, sous la situation, et en tête de l'écran **Prévision** : ce qu'il reste à dépenser **jusqu'au
prochain revenu**, et par jour. En ligne seulement. Toucher la carte ouvre le calcul, une ligne par élément.

- **Comptes** : courants, cartes et espèces, ouverts, dans votre total. Une carte dans le rouge diminue
  le chiffre.
- **Sont retirés** : les dépenses et les virements sortants prévus avant le revenu, les retards compris ;
  les soldes minimaux ; l'argent mis de côté pour un objectif sur ces comptes ; ce qui reste à mettre de
  côté ce mois. Les petites rentrées prévues avant le revenu sont ajoutées.
- **Le prochain revenu** est la première rentrée prévue, hors virement, qui vaut au moins la moitié de
  votre revenu habituel : la plus grosse rentrée présente dans chacune des deux dernières périodes de
  35 jours. Sans ce passé, elle est comparée à la plus grosse des deux prochains mois. Sans revenu
  habituel prévu, le calcul va jusqu'à la fin du mois, et le dit. Un revenu attendu hier ou aujourd'hui
  et pas encore confirmé n'est pas compté : il est nommé.
- **Un objectif sur un compte courant** : donnez-lui un montant mis de côté, sinon seul son effort du mois
  est retiré, pas le solde du compte.
- **Rien ne se retire deux fois** : un virement prévu vers le compte d'un objectif compte dans son effort
  du mois ; une facture prévue du même nom qu'une provision ne retire que le plus grand des deux montants.
- **Par jour** : d'aujourd'hui à la veille du revenu, arrondi vers le bas. S'il manque de l'argent, la
  carte dit combien.

Les dépenses habituelles ne sont pas retirées : ce sont elles que vous décidez. Les objectifs étant
personnels, deux personnes d'une famille peuvent lire deux chiffres.

## Ce qu'il reste à faire

La page **À faire** donne, dans l'ordre, ce qu'une séance de comptes a encore à régler :

1. **Importer** : un compte alimenté par des fichiers, qui bouge presque tous les mois (au moins 9 des 12 derniers), et dont
   la dernière ligne de banque, ou le dernier mouvement de titres importé, a plus de 31 jours.
2. **Classer** : les opérations sans catégorie des douze derniers mois, hors virements, ajustements et
   lignes exclues.
3. **Trancher** : les [noms](categories.md#ce-que-talent-apprend) que vous classez autrement que la liste de la famille.
4. **Virements à relier** : les [virements](importer.md#relier-les-virements) dont les deux côtés sont là sans être reliés.
5. **Vérifier** : le dernier mois entier, s'il a des opérations faites après votre dernier [contrôle](controler.md), et les
   lignes de banque à relier. Un compte jamais contrôlé ni importé n'y est pas.
6. **Confirmer** : les opérations prévues dont le jour est passé ; un virement entre deux de vos comptes
   compte une fois.
7. **Emprunts** : une échéance passée et pas [enregistrée](emprunts.md#enregistrer-une-echeance).
8. **Remboursements** : les [sommes attendues](#se-faire-rembourser) depuis plus de 60 jours.
9. **Budget** : les lignes de vos budgets qui dépassent, prévu compris.

Le bouton ouvre l'écran qui règle la chose, le nom du compte sa page ; revenez en arrière pour voir ce qui
reste. Une étape sans rien n'apparaît pas, et quand tout est fait la page dit **Vous êtes à jour**. Vous n'y
voyez que les comptes que vous pouvez modifier. Sur un ordinateur, **À faire** est dans la colonne ; sur un téléphone, on y va par le
lien de l'accueil, « 5 choses à faire » par exemple. La page de chaque espace reprend les lignes qui le
concernent. La page demande le réseau.

## Créer un compte

Dans **Comptes**, touchez **Nouveau compte** (sur un téléphone, sous **⋯**) : donnez un nom, un type, une devise et le solde de départ. Le **solde de départ** est
celui du compte à la date choisie, avant les opérations que vous saisirez. Mettez « - » devant une dette,
sauf pour un compte de type **Prêt** : voir [Emprunts](emprunts.md).

Avec l'IBAN, ou avec **choisir la banque**, Talent propose le nom, la devise et le site de la banque. L'IBAN
est lu sur votre appareil. Si le champ **Site de la banque** reste rempli, le serveur y cherche le logo à la
création. Plus tard, **Modifier le compte**, en haut à droite de la page du compte, permet de chercher un logo ou de choisir une de vos images.

La devise ne change plus dès que le compte contient une opération : pour un compte bancaire en trois
devises, créez trois comptes. Un nouveau compte n'est visible que de vous.

## Ranger ou fermer un compte

**Modifier le compte** permet aussi de le mettre dans un groupe, de le masquer ou de le retirer
du total. **Clôturer** garde l'historique ; il faut un solde à zéro et aucune opération prévue. **Supprimer**
enlève un compte sans opération. Pour effacer un compte avec tout ce qu'il contient, par exemple pour repartir de
zéro, cochez **Supprimer aussi tout ce qu'il contient** : opérations, relevés, lignes de banque et titres partent
sans retour possible, avec les imports qui n'ont servi qu'à lui, pour tous ceux qui y ont accès. L'autre côté de ses virements reste sur les autres
comptes, et le même fichier de la banque peut être importé à nouveau.

Pour ranger les comptes à votre façon, choisissez **Changer l'ordre** sur la page Comptes : des flèches
montent et descendent chacun, puis **Terminer le classement**.

## La prévoyance

Un compte épargne, actif ou titres peut porter la marque **2e pilier** ou **3a**, dans **Prévoyance**. Cet
argent n'est pas disponible : le compte sort alors du total, et une ligne **Prévoyance** donne sa somme à
part, sur la page Comptes, dans **Vérifier** et sur l'accueil d'un ordinateur. Chacun peut le remettre dans
son total, avec **Compter dans le total**.

L'écran **Placements > Prévoyance** réunit les comptes marqués et ce qui a été versé cette année sur chaque 3a.

La page d'un compte 3a dit ce qui a été **versé cette année** : les virements arrivés sur les comptes 3a,
moins ceux qui en repartent vers un autre compte. Saisissez donc un versement comme un virement, pas comme un
revenu. Le titulaire du compte voit aussi le plafond des salariés affiliés à une caisse de pension.

## Suivre le solde d'un compte

![Les comptes, avec un total par devise](images/comptes.webp)

La page d'un compte donne le solde, puis **Saisir une opération** et **Contrôler avec la banque** (pas pour un
[compte de titres](controler.md)). Elle montre
la [courbe](#lire-une-courbe) du solde (sur un téléphone, repliée sous **Évolution du solde**), comme celle du
[patrimoine net](rapports.md#patrimoine-net). Un compte de titres a une courbe par devise, argent et valeur ensemble ; un compte clôturé s'arrête à
sa clôture. Avec le seul droit « Solde », il n'y a pas de courbe.

## Lire une courbe

Les courbes d'un compte, du [patrimoine](rapports.md#patrimoine-net), d'une
[catégorie](rapports.md#cumul-dune-categorie), d'un [cours](titres.md#les-cours), d'un
[budget ou d'un objectif](budgets.md) et de la [prévision](rapports.md#prevision) se lisent de la même
façon.

- **Périodes** : **1 mois**, **1 an** (au départ) ou **Tout**. La prévision va sur 3, 6 ou 12 mois ;
  un budget et un rapport gardent leurs dates.
- **Choisir une date** : au départ, c'est le dernier jour. Touchez la courbe ou glissez à l'horizontale ;
  glisser à la verticale fait défiler la page, et la date choisie reste. À la souris, cliquez ou glissez.
  Au clavier : flèches (un point), Page haut et Page bas (dix), Début et Fin. Un lecteur d'écran annonce la
  date et la valeur.
- **Au-dessus** : la date choisie, sa valeur et, le plus souvent, l'écart depuis le début de la période.
- **Dessous, ce jour-là** : trois opérations au plus et **Voir les … opérations** (sous un cours, ce sont
  les mouvements du titre). Quand un point couvre
  plusieurs jours, la période est dite, par exemple « du 3 au 9 mars ».
- **Sur la courbe** : une échelle, les mois, et le plus haut et le plus bas de la période. Un cumul et un
  graphique par mois les donnent dessous. Montants masqués, l'échelle, le plus haut et le plus bas le sont
  aussi ; un cours reste affiché.
- **Tableau des chiffres** reprend les valeurs de la courbe.

Il faut deux jours connus pour tracer une ligne. Sans réseau, il n'y a pas de courbe. Là où l'on peut
choisir le type de graphique (**Sankey** ou **Barres**, **Cumul** ou **Par mois**), l'appareil retient
le choix.

## Saisir une dépense ou un revenu

![La saisie d'une dépense sur un téléphone : montant, tiers, catégorie, compte](images/saisie-telephone.webp){ width="300" }

Touchez **+**, tapez le montant, puis le commerçant. La catégorie se propose seule quand le nom est
[connu](categories.md). On peut calculer dans le montant, par exemple `12,50+3,80`.

**Répartir** partage une opération entre plusieurs catégories. Un revenu dans une catégorie de dépense
est un remboursement : il diminue cette dépense.

Sur un compte de titres et crypto, **+** propose d'abord les [mouvements de titres](titres.md#depuis).

Une opération datée du futur est **prévue** : elle ne compte pas dans le solde avant d'être confirmée.

Sous le montant, une ligne peut signaler une saisie qui existe déjà sur le même compte, avec le même
montant à trois jours près (« Déjà saisi le… », ou « Prévue le… » : la toucher ouvre l'opération, pour
la confirmer), ou une dépense de plus de trois fois le montant habituel chez ce tiers, à partir de cinq
dépenses. Elle n'empêche jamais d'enregistrer, et ne s'affiche ni pour un virement ni hors ligne.

### Depuis une facture QR

Sur une nouvelle opération, **Facture QR** lit une facture suisse et remplit la dépense :

- **sur téléphone**, prenez-la en photo, ou choisissez un PDF ou une image ;
- **sur ordinateur**, déposez le PDF ou l'image dans la fenêtre, ou choisissez le fichier.

Talent reprend le montant, le bénéficiaire et la communication (à défaut, la référence), sur un compte dans la devise
de la facture, francs ou euros. Le nom est celui du code, parfois celui de la maison mère : corrigez-le. Les autres
codes, TWINT ou lien web, sont ignorés ; si le fichier contient plusieurs factures, vous choisissez.

Le code ne dit pas quand payer : choisissez la date sous **À payer le**. Une date à venir en fait une opération
**prévue**, comptée dans le [reste à vivre](#le-reste-a-vivre) et reliée au paiement à l'import du relevé.
**Talent ne paie rien** : le paiement se fait chez votre banque.

La facture est lue sur l'appareil et n'est pas envoyée. La première lecture demande le réseau ; l'application installée
sait ensuite lire sans lui.

## Virements et changes

Un virement entre deux de vos comptes n'est ni une dépense ni un revenu. Entre deux devises, donnez le
montant parti et le montant arrivé : Talent garde les deux, sans inventer de taux. Seuls les frais
comptent comme une dépense.

## Corriger

Touchez une opération pour la voir : son historique, et les boutons **Modifier** et **Dupliquer**.

- **Annuler**, dans un formulaire, ferme l'écran sans rien garder.
- **Marquer annulée** garde l'opération visible, sans la compter ; **Rétablir** la reprend.
- **Supprimer** la retire.
- **Défaire** revient sur votre dernière action.
- **Pointer** indique que l'opération est sur le relevé de la banque.

Une opération venue d'un import ou reliée à une ligne de la banque garde son montant et son compte, et ne se
supprime pas : voir [Importer un relevé](importer.md#revenir-en-arriere).

Si deux personnes modifient la même opération, rien n'est écrasé : Talent montre chaque différence et
demande laquelle garder. Pour une [série](echeances.md) ou un [mouvement de titres](titres.md), rien n'est
écrit non plus : le message « Modifié entre-temps » s'affiche, votre saisie reste à l'écran, et la
nouvelle version se voit en rouvrant.

## Changer plusieurs opérations

Dans **Au quotidien > Opérations**, **Sélectionner** (sous **⋯** sur un téléphone) met une case devant chaque opération.
Filtrez d'abord si vous voulez, cochez, ou **Tout cocher** : tout ce que montre le filtre, 1 000 opérations au plus. Puis
**Catégorie** ou [**Projet**](projets.md), dès qu'il y en a un. Changer de filtre recommence le choix.

Un seul **Défaire** remet tout comme avant. Ne se cochent pas : les virements, l'argent d'un mouvement de titres, les
opérations annulées, celles qu'une échéance a écrites d'avance et celles d'un compte que vous ne pouvez pas modifier. Une
opération répartie sur plusieurs catégories garde les siennes ; la fenêtre dit combien sont dans ce cas. Une opération
verrouillée par un relevé se change aussi : ni son montant ni sa date ne bougent.

**Faire un virement** transforme les opérations cochées en virements avec un autre compte, par exemple des primes de 3a
saisies en dépenses avant que ce compte existe. Une dépense part vers ce compte, un revenu en vient ; Talent écrit l'autre
côté, le même jour. Le solde du compte de départ ne change pas, et ces opérations n'ont plus de catégorie. La fenêtre dit
combien restent telles quelles. Une opération comptabilisée avant la date de départ de l'autre compte est refusée. Pour les prochaines, faites de
l'[échéance](echeances.md) un virement.

Pour classer toujours de la même façon un libellé, à l'avenir aussi, faites plutôt une [règle](categories.md#les-regles).

## Se faire rembourser

Sur une dépense faite, touchez **À me faire rembourser** : le montant attendu (toute la dépense au plus) et,
si vous voulez, de qui. La dépense compte entière dans vos chiffres ; le remboursement la diminue quand il
arrive.

Quand l'argent est là, ouvrez l'entrée et, sous **Relier à ce qui est attendu**, cochez les dépenses qu'elle
paie, avec un montant pour chacune. Une entrée sans catégorie prend celle de la dépense, s'il n'y en a qu'une.

La page **Remboursements attendus** (espace **Au quotidien**) les range par qui rembourse, les plus anciennes d'abord ; l'accueil d'un
ordinateur dit la somme attendue, et **À faire** rappelle ce qui attend depuis plus de 60 jours. **N'attend plus rien** clôt le
reste (franchise, quote-part).

Un remboursement arrivé sur un compte que vous ne lisez pas ne se voit pas : l'attente vous paraît ouverte.

## Retrouver une opération

![La liste des opérations, par jour, avec la recherche et les filtres](images/operations.webp)

La liste **Toutes les opérations** est dans **Au quotidien > Opérations** ; avec le menu simple du téléphone,
on y va par **Chercher** ou **Tout voir** dans **Vérifier**. Sur un téléphone, les opérations à venir y tiennent
en une ligne, **À venir**, à déplier. **Importer** et **Défaire** sont en haut à droite.

Un seul champ cherche dans les tiers et les notes, sans tenir compte des accents
ni des majuscules, et par montant :

| Vous tapez | Vous trouvez |
| --- | --- |
| `coop` | « coop » dans le tiers, la note ou le texte de la banque (celui-ci seulement en ligne) |
| `49,90` ou `1'200` | ce texte, ou exactement ce montant |
| `> 50`, `>= 50`, `< 50`, `<= 50`, `= 50` | les montants comparés à 50 |
| `50..100` | de 50 à 100 |
| `coop > 50` | le texte et le montant à la fois |
| `50 eur` | les opérations en EUR seulement |

Les montants sont comparés sans le signe, dans la devise de chaque opération. Ce qui n'est pas compris
est cherché comme du texte.

**Filtres** choisit le compte, la catégorie (avec ses sous-catégories), le tiers (tapez le début de son nom), l'état et les dates.
Chaque filtre s'affiche sous le champ et s'enlève d'un geste. La liste dit le nombre d'opérations et
leur total par devise. La recherche et les filtres sont dans l'adresse de la page : retour, rechargement
et favori les retrouvent.

Sur un clavier, `/` ou `R` va au champ de recherche et `?` affiche les raccourcis. Les **Réglages**
ont trois parties : **Moi** (votre couleur, vos clés d'accès, codes de secours, appareils connectés et l'export de vos
données), **Famille** (les membres, les catégories et les tiers) et **Cet appareil** (la langue, le thème,
la police, la place du menu, les raccourcis et l'usage sans réseau).

## Couleur

Dans **Réglages**, **Moi** : vert (au départ), bleu, prune, terre cuite ou ardoise. La couleur est la vôtre :
elle vous suit sur tous vos appareils, sans rien changer pour les autres membres. Elle s'applique aussi sans
réseau ; pour la changer, le réseau est nécessaire. Après la déconnexion, l'appareil revient au vert. Ce qui a
un sens ne change pas : le rouge d'un dépassement, le vert d'un gain, les couleurs des catégories. L'icône de
l'application installée reste la même.

## Langue

L'application existe en **français**, **anglais**, **allemand** et **italien** (ceux de Suisse, pour ces deux
derniers). Au départ, c'est la langue du navigateur si elle est parmi les quatre, sinon le français. On la
change dans **Réglages**, **Cet appareil**, **Langue**, et dès l'écran de connexion. Le choix reste sur
l'appareil. L'application installée garde les quatre et change sans réseau.

Ce que le serveur écrit suit : les noms des [catégories de départ](categories.md), le
[dossier impôts](impots.md) et l'[export](export.md). Les traductions allemande et italienne ont été écrites et
relues par une IA, pas par une personne de ces langues. Ce guide est en français.

## Masquer les montants

L'**œil**, en haut de l'écran, remplace tous les montants par « ••• » ; le toucher encore les remontre. Sur ordinateur,
il est à côté du nom Talent. Les courbes gardent leur forme, sans chiffres ; les pourcentages et les cours de bourse
restent, comme ce que vous tapez dans un champ. Le choix reste sur l'appareil.

C'est un paravent contre un regard, pas une protection : qui tient l'appareil peut remontrer les montants. Un export
les contient toujours.

## Style, police et place du menu

Dans **Réglages**, **Cet appareil**. Ces choix s'appliquent tout de suite et restent sur cet appareil,
comme le thème.

**Style** : **Arrondi**, celui d'origine ; **Registre**, des filets sans cartes, comme un livre de comptes ; **Discret**, des panneaux
clairs et serrés. Les écrans montrent la même chose au même endroit, et la couleur choisie vaut pour les trois.

**Police** : l'habituelle, **Atkinson Hyperlegible** (très lisible), **OpenDyslexic** (pensée pour la
dyslexie) ou une police à empattements de l'appareil. Chaque choix est écrit dans sa propre police. Les
fichiers viennent de Talent, jamais d'un autre site ; une police choisie marche ensuite sans réseau. Les
chiffres restent alignés (avec OpenDyslexic, ce sont ceux d'Atkinson Hyperlegible).

**Menu**, sur ordinateur seulement : **à gauche** ou **en haut**. En haut, les écrans de chaque espace et les
raccourcis vers les comptes sont dans un menu à côté de leur nom (la flèche). Il s'ouvre aussi au clavier : Entrée ou flèche bas,
les flèches pour passer d'une entrée à l'autre, Échap pour fermer. Sur téléphone, rien ne change.

## Quelle version est utilisée

En bas de **Réglages**, **Cet appareil**, « Version 0.20.0 » mène aux nouveautés de cette version, et « Build 1a2b3c4 du
30 décembre 2026 » au code exact. C'est ce dont est fait l'écran que vous voyez : après une mise à jour du serveur, l'app
propose de se recharger ; tant que vous ne l'avez pas fait, elle montre encore l'ancienne version.
