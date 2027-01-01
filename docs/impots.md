# Dossier impôts

**Bilans > Dossier impôts** (sur un téléphone, avec le menu complet) donne, pour une année, les chiffres à reporter dans la déclaration,
sous les codes de la déclaration vaudoise (guide 2025). Les chiffres servent dans tout canton, seuls
les codes sont vaudois. Ce n'est pas une déclaration.

À l'écran, les titres des codes sont dans la langue de l'application. Dans le CSV en anglais, en allemand ou en
italien, chaque titre est suivi du titre français, celui du formulaire, entre parenthèses.

## Préparer l'année

1. Chaque compte doit commencer au plus tard le 1er janvier : changez au besoin sa date et son solde
   de départ.
2. Importez les relevés de toute l'année.
3. Classez les opérations. Saisissez ou importez le cours des titres au 31 décembre.

## Lire le dossier

![Le dossier impôts : ce qui manque, puis les chiffres par code vaudois](images/impots.webp)

**Il manque** vient en premier : comptes commencés en cours d'année, opérations sans catégorie, virements à relier, titres
sans cours ou au cours ancien, comptes dont vous ne voyez que le solde, prêts dont les intérêts ne sont
pas connus. Tant que cette liste n'est pas vide, les chiffres peuvent être incomplets.

Les virements à relier faussent deux chiffres : un versement au 3a classé en catégorie manque au 310, et un achat
de crypto compté deux fois peut faire apparaître une dette au 610. Seuls sont comptés ceux des comptes que vous
pouvez modifier, et dont les deux côtés sont dans Talent. Un compte de titres ou de crypto parmi les dettes est
donc à vérifier, même si rien ne manque.

| Code | Ce que Talent donne |
| --- | --- |
| 300 | Primes d'assurance maladie payées |
| 310 | Versements au 3a, par personne |
| 410 | Comptes : solde au 31.12 et intérêts bruts reçus. Titres : quantité, cours, valeur, dividendes, impôt retenu, achats et ventes |
| 420 | Espèces et crypto |
| 445 | Comptes de type Bien. Un immeuble va au code 500, à son estimation fiscale, le mobilier au 440 |
| 610 | Prêts et comptes à découvert : dette au 31.12 et intérêts payés |
| 618, 670 | Formation, frais de garde |
| 710 | Frais de santé payés, moins les remboursements reçus dans l'année ; à côté, ce qui est encore attendu |
| 720 | Dons. Ceux aux Églises et les cotisations de membre ne comptent pas |

La rubrique vient de la catégorie. Les catégories de départ Revenus Financiers, Santé, Assurance
Maladie, Dons et Formation en ont une d'office. Pour les frais de garde, ou pour changer une autre
catégorie : **Réglages > Catégories > Dans le dossier impôts**. Une sous-catégorie suit sa catégorie.
Une catégorie renommée garde sa rubrique. Renommée avant la version 0.28.3, elle l'a perdue :
choisissez-la à nouveau.

Une année en cours est **provisoire**. Le dossier s'imprime en A4 et se télécharge en CSV (bouton en haut
à droite), avec le code en première colonne.

## Ce qu'il ne fait pas

- Il ne convertit rien et ne plafonne rien : le logiciel d'impôt applique les limites et les forfaits.
- Les cours officiels de l'Administration fédérale des contributions l'emportent sur ceux de Talent.
- Il ne montre que ce que vous lisez : un couple qui remplit ensemble doit se donner la lecture des
  comptes utiles.
- Il ne connaît ni le salaire (le certificat de salaire fait foi), ni la valeur fiscale des immeubles,
  ni les frais professionnels.
