# Emprunts

Un emprunt est un compte de type **Prêt**. Son solde est ce qu'il vous reste à rembourser, en négatif :
il compte dans votre patrimoine comme les autres comptes.

## Créer le compte

Dans **Comptes**, créez un compte, choisissez le type **Prêt** et indiquez le **capital restant dû**, en
chiffre positif, avec sa date. Les échéances d'avant cette date sont déjà comprises dans ce montant.

## Renseigner les conditions

Sur la page du compte, **Renseigner les conditions** :

- **Mensualité fixe** : la même somme à chaque échéance, pendant un nombre d'échéances donné.
- **Hypothèque** : les intérêts, plus un remboursement fixe à chaque échéance (vide : intérêts seuls).
- Une échéance tous les 1, 3, 6 ou 12 mois, à partir de la première.
- Le taux annuel. Quand il change, ajoutez un **changement de taux** avec sa date : le passé ne bouge pas.
- En option : l'assurance par échéance, le compte qui paie, les catégories des intérêts et de l'assurance.

La mensualité est calculée. Si votre banque en prélève une autre, saisissez la sienne. Le taux d'une
échéance est le taux annuel multiplié par le nombre de mois, divisé par 12.

Le changement des conditions demande d'être titulaire du compte. Le compte qui paie n'est montré qu'à
ceux qui le voient.

## Le tableau

![Un emprunt : le capital restant dû, la prochaine échéance et le tableau](images/emprunt.webp)

La page montre le capital restant dû, la prochaine échéance avec ses parts, la fin prévue, les intérêts
encore à payer et le tableau des échéances. Le tableau part toujours du **solde réel** : si la banque a
compté autrement, la suite se recalcule. La dernière échéance absorbe les arrondis.

## Enregistrer une échéance

**Enregistrer l'échéance** écrit en une fois :

- un virement du compte qui paie vers le prêt, pour tout le montant payé ;
- sur le prêt, une dépense pour les intérêts et l'assurance.

Le reste rembourse le capital. Les montants se modifient. Il faut le droit de saisir sur les deux comptes,
et ils doivent être dans la même devise.

Si le virement existe déjà, par exemple après un import, choisissez-le : seule la dépense s'écrit.

**Défaire** retire tout ce qui a été écrit, et l'échéance est de nouveau à payer. C'est aussi le cas si
vous supprimez le virement ou la dépense.

Une échéance passée et pas enregistrée est nommée dans **À faire**.
