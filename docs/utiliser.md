# Utiliser

## Créer un compte

Dans **Comptes**, touchez **Nouveau compte** : donnez un nom, un type, une devise et le solde de départ. Le **solde de départ** est
celui du compte à la date choisie, avant les opérations que vous saisirez. Mettez « - » devant une dette.

Avec l'IBAN, ou avec **choisir la banque**, Talent propose le nom, la devise et le site de la banque. L'IBAN
est lu sur votre appareil. Si le champ **Site de la banque** reste rempli, le serveur y cherche le logo à la
création. Plus tard, **Modifier le compte** permet de chercher un logo ou de choisir une de vos images.

La devise ne change plus dès que le compte contient une opération : pour un compte bancaire en trois
devises, créez trois comptes. Un nouveau compte n'est visible que de vous.

## Ranger ou fermer un compte

**Modifier le compte** permet aussi de le mettre dans un groupe, de le masquer de l'accueil ou de le retirer
du total. **Clôturer** garde l'historique ; il faut un solde à zéro et aucune opération prévue. Seul un compte
sans opération peut être supprimé.

## Suivre le solde d'un compte

La page d'un compte que vous lisez montre son solde à la fin de chaque jour, sur **1 mois**, **1 an** ou
**Tout**, et se lit comme la courbe du [patrimoine net](rapports.md#patrimoine-net). Un compte de titres
a une courbe par devise, argent et valeur ensemble ; un compte clôturé s'arrête à sa clôture. Avec le
seul solde, ou sans réseau, il n'y a pas de courbe.

## Saisir une dépense ou un revenu

Touchez **+**, tapez le montant, puis le commerçant. La catégorie se propose seule quand le nom est
[connu](categories.md). On peut calculer dans le montant, par exemple `12,50+3,80`.

**Répartir** partage une opération entre plusieurs catégories. Un revenu dans une catégorie de dépense
est un remboursement : il diminue cette dépense.

Une opération datée du futur est **prévue** : elle ne compte pas dans le solde avant d'être confirmée.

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
demande laquelle garder.

## Retrouver une opération

Dans **Opérations**, un seul champ cherche dans les tiers et les notes, sans tenir compte des accents
ni des majuscules, et par montant :

| Vous tapez | Vous trouvez |
| --- | --- |
| `coop` | « coop » dans le tiers ou la note |
| `49,90` ou `1'200` | ce texte, ou exactement ce montant |
| `> 50`, `>= 50`, `< 50`, `<= 50`, `= 50` | les montants comparés à 50 |
| `50..100` | de 50 à 100 |
| `coop > 50` | le texte et le montant à la fois |
| `50 eur` | les opérations en EUR seulement |

Les montants sont comparés sans le signe, dans la devise de chaque opération. Ce qui n'est pas compris
est cherché comme du texte.

**Filtres** choisit le compte, la catégorie (avec ses sous-catégories), le tiers, l'état et les dates.
Chaque filtre s'affiche sous le champ et s'enlève d'un geste. La liste dit le nombre d'opérations et
leur total par devise. La recherche et les filtres sont dans l'adresse de la page : retour, rechargement
et favori les retrouvent.

Sur un clavier, `/` ou `R` va au champ de recherche et `?` affiche les raccourcis. Les **Réglages**
ont trois parties : **Moi** (vos clés d'accès, codes de secours, appareils connectés et l'export de vos
données), **Famille** (les membres, les catégories et les tiers) et **Cet appareil** (la langue, le thème,
les raccourcis et l'usage sans réseau).
