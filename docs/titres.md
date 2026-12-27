# Titres et crypto

Un compte de type **Titres et crypto** est un compte comme les autres : il a une devise, et son solde
est l'argent disponible chez le courtier. S'y ajoutent des **positions**, une par titre ou crypto.
Acheter déplace de l'argent vers une position ; vendre fait l'inverse.

## Commencer

1. **Comptes**, « Nouveau compte », type « Titres et crypto ». Le solde au départ est l'argent
   disponible ce jour-là.
2. Sur la page du compte, **Nouveau titre** : nom, symbole, ISIN si vous le connaissez, nature et
   devise de cotation.
3. **Saisir un mouvement**. Pour ce que vous déteniez déjà, choisissez « Entrée de titres » avec la
   quantité et son coût total.

Les exports de Selma et de Revolut s'[importent](importer.md#titres-et-crypto) au lieu d'être saisis.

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

Un achat, une vente ou un dividende créent une opération sur le compte. Elle se pointe, se contrôle
avec la banque et se relie à une ligne de banque comme les autres, mais elle ne se modifie, ne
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

## Les cours

Saisissez un cours sur la page d'un titre, ou importez un fichier CSV dont la première ligne nomme
les colonnes `ISIN` ou `symbol`, `date`, `price` (ou `cours`) et `currency` (ou `devise`). Un cours vaut
pour toutes vos positions de même ISIN, sinon de même symbole, dans la même devise. Un achat ou une
vente donne aussi un cours, que la saisie ou le fichier remplace.

Un cours est celui d'une unité **au jour dit** : après une division, les cours d'avant sont
recalculés pour les nouvelles unités. Saisissez ou importez donc le cours qu'avait le titre ce jour-là,
pas un cours corrigé des divisions. Sur un compte clôturé, plus de cours ni de changement de nom.

Talent ne va chercher aucun cours sur Internet. Un cours de plus de cinq jours ouvrés (trois jours
pour une crypto) est signalé comme ancien.

## Dans les totaux

La valeur des positions s'ajoute à l'argent dans le total des comptes et le patrimoine, devise par
devise, sans conversion. Sans cours, la position n'est pas comptée et le total la nomme : jamais de
zéro à sa place. Avec le droit « Solde », on voit l'argent et la valeur totale par devise, jamais les
titres.
